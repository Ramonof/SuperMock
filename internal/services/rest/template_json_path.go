package rest

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/ohler55/ojg/jp"
	"github.com/ohler55/ojg/oj"
)

func cutTemplateWord(s, word string) (string, bool) {
	s = strings.TrimLeft(s, " \t\r\n")
	rest, ok := strings.CutPrefix(s, word)
	if !ok || len(rest) == 0 || !strings.ContainsRune(" \t\r\n", rune(rest[0])) {
		return "", false
	}
	return strings.TrimLeft(rest, " \t\r\n"), true
}

func parseBodyPathArgument(args, close string) (string, string, error) {
	arg, ok := cutTemplateWord(args, "request.body")
	if !ok {
		arg, ok = cutTemplateWord(args, "originalRequest.body")
	}
	if !ok || len(arg) < 2 || (arg[0] != '\'' && arg[0] != '"') {
		return "", "", errors.New("path helper requires request.body and a quoted expression")
	}
	return quotedTemplateArgument(arg, close)
}

func quotedTemplateArgument(arg, close string) (string, string, error) {
	value, tail, err := readQuotedArgument(arg)
	if err != nil {
		return "", "", err
	}
	rest, closed := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\n"), close)
	if !closed {
		return "", "", errors.New("invalid path template arguments")
	}
	return value, rest, nil
}

func readQuotedArgument(arg string) (string, string, error) {
	quote := arg[0]
	var expression strings.Builder
	for i := 1; i < len(arg); i++ {
		switch {
		case arg[i] == quote:
			return expression.String(), arg[i+1:], nil
		case arg[i] == '\\' && i+1 < len(arg) && (arg[i+1] == quote || arg[i+1] == '\\'):
			i++
		}
		expression.WriteByte(arg[i])
	}
	return "", "", errors.New("unclosed path template argument")
}

type templateJSONDocument struct {
	parsed      bool
	value       any
	query       any
	queryParsed bool
}

// Only request.body is immutable for the whole response. Variables and loop
// items must be resolved in the scope where the path is evaluated.
func (r *templateRenderer) pathDocument(p templatePart, scope []loopItem) (*templateJSONDocument, error) {
	if p.pathSource == nil {
		if err := r.loadBody(); err != nil {
			return nil, err
		}
		return &r.document, r.document.parse(r.body)
	}
	source := *p.pathSource
	v, err := r.operandValue(source, scope)
	if err != nil {
		return nil, err
	}
	if source.collection {
		if items, ok := v.([]any); ok && len(items) == 1 {
			v = items[0]
		}
	}
	if input, ok := v.(string); ok {
		if err := r.checkJSONInput(input); err != nil {
			return nil, err
		}
		doc := new(templateJSONDocument)
		return doc, doc.parse(input)
	}
	return &templateJSONDocument{parsed: true, value: v}, nil
}

func (doc *templateJSONDocument) parse(body string) error {
	if !doc.parsed {
		doc.parsed = true
		if utf8.ValidString(body) && json.Valid([]byte(body)) {
			dec := json.NewDecoder(strings.NewReader(body))
			dec.UseNumber()
			var err error
			if doc.value, err = readTemplateJSON(dec); err != nil {
				return err
			}
		}
	}
	return nil
}

func (doc *templateJSONDocument) selectValue(path jp.Expr, limit int) (string, error) {
	if doc.value == nil {
		return "", nil
	}
	if path.Normal() {
		value, _ := path.FirstFound(doc.value)
		return jsonTemplateText(value)
	}
	// OJG predicates compare native numbers. Read the selected locations
	// from the original document to preserve numeric precision in the output.
	const maxResults = 4096
	locations, err := doc.locations(path, maxResults+1)
	if err != nil {
		return "", err
	}
	if len(locations) > maxResults {
		return "", errors.New("too many JSONPath results")
	}
	var out strings.Builder
	out.WriteByte('[')
	for i, location := range locations {
		value, _ := location.FirstFound(doc.value)
		data, err := json.Marshal(plainTemplateJSON(value))
		if err != nil {
			return "", err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		if out.Len()+len(data)+1 > limit {
			return "", errors.New("rendered JSONPath exceeds size limit")
		}
		out.Write(data)
	}
	out.WriteByte(']')
	return out.String(), nil
}

func (doc *templateJSONDocument) locations(path jp.Expr, limit int) ([]jp.Expr, error) {
	if !doc.queryParsed {
		var err error
		doc.query, err = nativeJSONQuery(doc.value)
		if err != nil {
			return nil, err
		}
		doc.queryParsed = true
	}
	return path.Locate(doc.query, limit), nil
}

// OJG predicates compare native numbers. Preserve object encounter order in
// the query tree, and retain the original number lexemes for rendering.
func nativeJSONQuery(value any) (any, error) {
	switch v := value.(type) {
	case *templateJSONObject:
		m := make(map[string]any, len(v.fields))
		for key, child := range v.fields {
			var err error
			m[key], err = nativeJSONQuery(child)
			if err != nil {
				return nil, err
			}
		}
		return &templateJSONObject{keys: v.keys, fields: m}, nil
	case []any:
		a := make([]any, len(v))
		for i, child := range v {
			var err error
			a[i], err = nativeJSONQuery(child)
			if err != nil {
				return nil, err
			}
		}
		return a, nil
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, nil
		}
		return oj.ParseString(v.String())
	default:
		return value, nil
	}
}

func (p *templateParser) jsonPathArguments(pattern, close string, part *templatePart, depth int) (string, error) {
	expr, tail, err := p.operand(pattern, depth+1)
	if err != nil {
		return "", err
	}
	if expr.field == "constant" {
		path, ok := expr.constant.(string)
		if !ok || !strings.HasPrefix(path, "$") {
			return "", errors.New("JSONPath must start with $")
		}
		part.path, err = jp.ParseString(path)
		if err != nil {
			return "", err
		}
	} else {
		part.pathExpr = &expr
	}
	rest := strings.TrimLeft(tail, " \t\r\n")
	if arg, ok := strings.CutPrefix(rest, "default="); ok && len(tail) != len(rest) {
		p.count++
		if p.count > 4096 {
			return "", errors.New("too many template expressions")
		}
		fallback, next, err := p.operand(arg, depth+1)
		if err != nil {
			return "", err
		}
		part.pathDefault = &fallback
		rest = strings.TrimLeft(next, " \t\r\n")
	}
	tail, ok := strings.CutPrefix(rest, close)
	if !ok {
		return "", errors.New("invalid path template arguments")
	}
	return tail, nil
}

// An existing array with no hits is still a result. Only a missing definite
// prefix (before a wildcard, filter or slice) triggers the fallback.
func missingPathPrefix(value any, path jp.Expr) bool {
	for i, frag := range path {
		switch frag.(type) {
		case jp.Root, jp.Child, jp.Nth:
			continue
		default:
			if i <= 1 {
				return false
			}
			_, found := path[:i].FirstFound(value)
			return !found
		}
	}
	return false
}

func (r *templateRenderer) jsonPathFallback(p templatePart, scope []loopItem) (any, error) {
	if p.pathDefault == nil {
		return nil, nil
	}
	v, err := r.operandValue(*p.pathDefault, scope)
	if err == nil && p.pathDefault.collection {
		if values, ok := v.([]any); ok && len(values) == 1 {
			return values[0], nil
		}
	}
	return v, err
}

// Arguments can depend on the current loop item even when the source is
// request.body. Evaluate them through operandValue rather than a cached path.
func (p *templatePart) hasPathArguments() bool {
	return p.pathDefault != nil || p.pathExpr != nil
}

func (r *templateRenderer) dynamicJSONPath(expr templatePart, scope []loopItem) (jp.Expr, error) {
	v, err := r.operandValue(expr, scope)
	if err != nil {
		return nil, err
	}
	if items, ok := v.([]any); ok && expr.collection && len(items) == 1 {
		v = items[0]
	}
	path, ok := v.(string)
	if !ok || len(path) > 4096 || !strings.HasPrefix(path, "$") {
		return nil, errors.New("expected a rooted JSONPath up to 4096 bytes")
	}
	if len(path) > 65536-r.steps {
		return nil, errors.New("JSONPath exceeds template processing limit")
	}
	r.steps += len(path)
	parsed, err := jp.ParseString(path)
	if err != nil {
		return nil, err
	}
	if len(parsed) > 128 {
		return nil, errors.New("too many JSONPath segments")
	}
	return parsed, nil
}
