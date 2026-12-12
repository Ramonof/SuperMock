package rest

import (
	"encoding/json"
	"errors"
	"strings"
)

type conditionalBranch struct {
	test   *templatePart
	invert bool
	body   []templatePart
}

func conditionalStart(tail string) (string, string) {
	for _, kind := range []string{"if", "unless"} {
		if args, ok := cutTemplateWord(tail, "#"+kind); ok {
			return kind, args
		}
	}
	return "", ""
}

func (p *templateParser) parseConditional(kind, args string, part *templatePart) error {
	if p.nesting >= 32 {
		return errors.New("template blocks exceed nesting limit")
	}
	p.nesting++
	defer func() { p.nesting-- }()
	invert := kind == "unless"
	for {
		test, rest, err := p.conditionArgument(args)
		if err != nil {
			return err
		}
		p.source = rest
		body, stop, err := p.sequence()
		if err != nil {
			return err
		}
		part.branches = append(part.branches, conditionalBranch{test: test, invert: invert, body: body})
		if stop == "else if" {
			args, invert = p.source, false
			continue
		}
		if stop == "else" {
			body, stop, err = p.sequence()
			if err != nil {
				return err
			}
			part.branches = append(part.branches, conditionalBranch{body: body})
		}
		if stop != "/"+kind {
			return errors.New("missing /" + kind)
		}
		return nil
	}
}

func (p *templateParser) conditionArgument(args string) (*templatePart, string, error) {
	test := &templatePart{}
	if sub, ok := strings.CutPrefix(args, "("); ok {
		tail, found, err := parseBodyPath(sub, ")", test)
		if err != nil {
			return nil, "", err
		}
		rest, closed := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\n"), "}}")
		if !found || !closed {
			return nil, "", errors.New("invalid conditional subexpression")
		}
		return test, rest, nil
	}
	if len(args) > 0 && (args[0] == '\'' || args[0] == '"') {
		value, rest, err := quotedTemplateArgument(args, "}}")
		test.field, test.key = "constant", value
		return test, rest, err
	}
	expr, rest, ok := strings.Cut(args, "}}")
	if !ok {
		return nil, "", errors.New("unclosed condition")
	}
	expr = strings.TrimSpace(expr)
	switch expr {
	case "false", "null", "undefined":
		test.field = "constant"
	case "true":
		test.field, test.key = "constant", "true"
	default:
		if len(expr) > 0 && strings.ContainsRune("-0123456789", rune(expr[0])) && json.Valid([]byte(expr)) {
			test.field = "constant"
			if nonzeroJSONNumber(expr) {
				test.key = "true"
			}
		} else if err := p.field(expr, test); err != nil {
			return nil, "", err
		}
	}
	return test, rest, nil
}

// Inspect the significand so valid JSON numbers outside the float64 range retain their value.
func nonzeroJSONNumber(number string) bool {
	if end := strings.IndexAny(number, "eE"); end >= 0 {
		number = number[:end]
	}
	return strings.ContainsAny(number, "123456789")
}

func (r *templateRenderer) writeConditional(out *strings.Builder, branches []conditionalBranch, scope []loopItem, limit int) error {
	for _, branch := range branches {
		if branch.test != nil {
			if len(scope) > 0 {
				if err := r.loopStep(); err != nil {
					return err
				}
			}
			truth, err := r.conditionValue(branch.test, scope)
			if err != nil {
				return err
			}
			if truth == branch.invert {
				continue
			}
		}
		return r.write(out, branch.body, scope, limit)
	}
	return nil
}

func (r *templateRenderer) conditionValue(test *templatePart, scope []loopItem) (bool, error) {
	// Path helpers read the same request body on every loop iteration.
	if len(scope) == 0 || (test.xmlPath == nil && test.path == nil) {
		return r.truth(*test, scope)
	}
	if value, ok := r.pathConditions[test]; ok {
		return value, nil
	}
	value, err := r.truth(*test, scope)
	if err == nil {
		if r.pathConditions == nil {
			r.pathConditions = make(map[*templatePart]bool)
		}
		r.pathConditions[test] = value
	}
	return value, err
}

func (r *templateRenderer) truth(p templatePart, scope []loopItem) (bool, error) {
	switch p.field {
	case "constant":
		return p.key != "", nil
	case "loopKey":
		item := scope[len(scope)-1-p.depth]
		if item.key == nil {
			return item.index != 0, nil
		}
		return *item.key != "", nil
	case "jsonItem":
		return jsonTruthy(scopedJSONValue(p, scope)), nil
	case "@first":
		return scope[len(scope)-1].index == 0, nil
	case "@last":
		item := scope[len(scope)-1]
		return item.index+1 == item.count, nil
	case "@index":
		return scope[len(scope)-1].index != 0, nil
	case "item":
		item := scope[len(scope)-1-p.depth]
		return item.detail == nil || *item.detail != "", nil
	case "errors":
		return len(r.contract.details) > 0, nil
	case "csvRows":
		if r.contract != nil {
			return false, errors.New("no data source on validation errors")
		}
		return len(r.rows.Rows) > 0, nil
	case "jsonPath", "xPath", "soapXPath":
		if err := r.loadBody(); err != nil {
			return false, err
		}
		if p.xmlPath != nil {
			return r.xmlDoc.Test(r.body, p.xmlPath, p.field == "soapXPath")
		}
		doc := &r.document
		if err := doc.parse(r.body); err != nil || doc.value == nil {
			return false, err
		}
		if !p.path.Normal() {
			hits, err := doc.locations(p.path, 1)
			return len(hits) > 0, err
		}
		v, _ := p.path.FirstFound(doc.value)
		return jsonTruthy(v), nil
	}
	if p.collection {
		_, present := r.request.lookup(p)
		return present, nil
	}
	value, err := r.value(p, scope, maxTemplateOutput)
	return value != "", err
}

func jsonTruthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		return nonzeroJSONNumber(v.String())
	case []any:
		return len(v) > 0
	default:
		return true
	}
}
