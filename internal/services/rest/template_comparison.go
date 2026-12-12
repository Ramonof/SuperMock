package rest

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"SuperStub/internal/domain/models"
)

func isComparison(op string) bool {
	switch op {
	case "eq", "neq", "lt", "lte", "gt", "gte":
		return true
	}
	return false
}

func comparisonStart(source string) (string, string) {
	source = strings.TrimLeft(source, " \t\r\n")
	i := strings.IndexAny(source, " \t\r\n(){}")
	if i > 0 && isComparison(source[:i]) {
		if rest, ok := cutTemplateWord(source, source[:i]); ok {
			return source[:i], rest
		}
	}
	return "", ""
}

func (p *templateParser) comparison(op, args, close string, depth int) (*templatePart, string, error) {
	p.count += 2
	if p.count > 4096 {
		return nil, "", errors.New("too many template expressions")
	}
	left, tail, err := p.operand(args, depth+1)
	if err != nil {
		return nil, "", err
	}
	next := strings.TrimLeft(tail, " \t\r\n")
	if next == tail {
		return nil, "", errors.New("comparison requires two arguments")
	}
	right, tail, err := p.operand(next, depth+1)
	if err != nil {
		return nil, "", err
	}
	rest, ok := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\n"), close)
	if !ok {
		return nil, "", errors.New("unexpected comparison arguments")
	}
	return &templatePart{field: op, operands: []templatePart{left, right}}, rest, nil
}

// Parse one argument and leave the next delimiter to its enclosing expression.
func (p *templateParser) operand(args string, depth int) (templatePart, string, error) {
	var part templatePart
	if args == "" || depth > 32 {
		return part, "", errors.New("missing or deeply nested template argument")
	}
	if args[0] == '\'' || args[0] == '"' {
		v, rest, err := readQuotedArgument(args)
		part.field, part.constant = "constant", v
		return part, rest, err
	}
	if sub, ok := strings.CutPrefix(args, "("); ok {
		if op, values := comparisonStart(sub); op != "" {
			comparison, rest, err := p.comparison(op, values, ")", depth)
			if err != nil {
				return part, "", err
			}
			return *comparison, rest, nil
		}
		tail, found, err := parseBodyPath(sub, ")", &part)
		if !found {
			return part, "", errors.New("unknown template subexpression")
		}
		return part, tail, err
	}
	end := 0
	bracket := false
	for ; end < len(args); end++ {
		c := args[end]
		if !bracket && strings.ContainsRune(" \t\r\n(){}", rune(c)) {
			break
		}
		switch c {
		case '[':
			bracket = true
		case ']':
			bracket = false
		}
	}
	expr := args[:end]
	part.field = "constant"
	switch expr {
	case "true":
		part.constant = true
	case "false":
		part.constant = false
	case "null", "undefined":
	default:
		if len(expr) > 0 && strings.ContainsRune("-0123456789", rune(expr[0])) && json.Valid([]byte(expr)) {
			part.constant = json.Number(expr)
		} else if err := p.field(expr, &part); err != nil {
			return part, "", err
		}
	}
	return part, args[end:], nil
}

func (r *templateRenderer) compare(p templatePart, scope []loopItem) (bool, error) {
	if len(scope) > 0 {
		if err := r.loopStep(); err != nil {
			return false, err
		}
	}
	left, err := r.operandValue(p.operands[0], scope)
	if err != nil {
		return false, err
	}
	right, err := r.operandValue(p.operands[1], scope)
	if err != nil {
		return false, err
	}
	if p.field == "eq" || p.field == "neq" {
		equal, err := r.templateEqual(left, right, len(scope) > 0)
		return equal == (p.field == "eq"), err
	}
	order, ok, err := templateOrder(left, right)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, errors.New("ordering requires two numbers, two strings or two booleans")
	}
	switch p.field {
	case "lt":
		return order < 0, nil
	case "lte":
		return order <= 0, nil
	case "gt":
		return order > 0, nil
	default:
		return order >= 0, nil
	}
}

func (r *templateRenderer) operandValue(p templatePart, scope []loopItem) (any, error) {
	if p.operands != nil {
		return r.compare(p, scope)
	}
	switch p.field {
	case "constant":
		return p.constant, nil
	case "jsonItem":
		return scopedJSONValue(p, scope), nil
	case "@first", "@last":
		return r.truth(p, scope)
	case "@index":
		return json.Number(strconv.Itoa(scope[len(scope)-1].index)), nil
	case "loopKey":
		item := scope[len(scope)-1-p.depth]
		if item.key == nil {
			return json.Number(strconv.Itoa(item.index)), nil
		}
		return *item.key, nil
	case "response.status":
		return json.Number(strconv.Itoa(r.contract.status)), nil
	case "port":
		value, _ := r.request.lookup(p)
		return json.Number(value), nil
	case "query", "headers", "cookies", "segment":
		if p.collection {
			values := r.request.values(p)
			if values == nil {
				return nil, nil
			}
			items := make([]any, len(values))
			for i, v := range values {
				items[i] = v
			}
			return items, nil
		}
		if v, ok := r.request.lookup(p); ok {
			return v, nil
		}
		return nil, nil
	case "jsonPath":
		if err := r.loadBody(); err != nil {
			return nil, err
		}
		if err := r.document.parse(r.body); err != nil || r.document.value == nil {
			return nil, err
		}
		if p.path.Normal() {
			v, _ := p.path.FirstFound(r.document.value)
			return v, nil
		}
		hits, err := r.document.locations(p.path, 4097)
		if err != nil {
			return nil, err
		}
		if len(hits) > 4096 {
			return nil, errors.New("too many JSONPath results")
		}
		items := make([]any, len(hits))
		for i, hit := range hits {
			items[i], _ = hit.FirstFound(r.document.value)
		}
		return items, nil
	default:
		return r.value(p, scope, maxTemplateOutput)
	}
}

func templateOrder(left, right any) (int, bool, error) {
	switch a := left.(type) {
	case json.Number:
		if b, ok := right.(json.Number); ok {
			n, err := models.CompareJSONNumbers(a, b)
			return n, true, err
		}
	case string:
		if b, ok := right.(string); ok {
			return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b))), true, nil
		}
	case bool:
		if b, ok := right.(bool); ok {
			if a == b {
				return 0, true, nil
			}
			if a {
				return 1, true, nil
			}
			return -1, true, nil
		}
	}
	return 0, false, nil
}

func (r *templateRenderer) templateEqual(left, right any, inLoop bool) (bool, error) {
	if inLoop {
		if err := r.loopStep(); err != nil {
			return false, err
		}
	}
	switch a := left.(type) {
	case nil:
		return right == nil, nil
	case string:
		b, ok := right.(string)
		return ok && a == b, nil
	case []any:
		b, ok := right.([]any)
		if !ok || len(a) != len(b) {
			return false, nil
		}
		for i, v := range a {
			if same, err := r.templateEqual(v, b[i], inLoop); !same || err != nil {
				return false, err
			}
		}
		return true, nil
	case *templateJSONObject:
		b, ok := right.(*templateJSONObject)
		if !ok || len(a.keys) != len(b.keys) {
			return false, nil
		}
		for k, v := range a.fields {
			other, found := b.fields[k]
			if !found {
				return false, nil
			}
			if same, err := r.templateEqual(v, other, inLoop); !same || err != nil {
				return false, err
			}
		}
		return true, nil
	default:
		n, ok, err := templateOrder(left, right)
		return ok && n == 0, err
	}
}
