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

func conditionalStart(tail, prefix string) (string, string) {
	for _, kind := range []string{"if", "unless", "matches"} {
		if args, ok := cutTemplateWord(tail, prefix+kind); ok {
			return kind, args
		}
	}
	tail = strings.TrimLeft(tail, " \t\r\n")
	if rest, ok := strings.CutPrefix(tail, prefix); ok {
		return predicateStart(rest)
	}
	return "", ""
}

func (p *templateParser) parseConditional(kind, args string, part *templatePart) error {
	if p.nesting >= 32 {
		return errors.New("template blocks exceed nesting limit")
	}
	p.nesting++
	defer func() { p.nesting-- }()
	branchKind := kind
	for {
		var test *templatePart
		var rest string
		var err error
		if branchKind == "matches" {
			var call *templateHelperCall
			call, rest, err = p.parseTemplateHelper(branchKind, args, "}}", 0)
			test = &templatePart{field: branchKind, helper: call}
		} else if isPredicateHelper(branchKind) {
			test, rest, err = p.parsePredicate(branchKind, args, "}}", 0)
		} else {
			test, rest, err = p.conditionArgument(args)
		}
		if err != nil {
			return err
		}
		p.source = rest
		body, stop, err := p.sequence()
		if err != nil {
			return err
		}
		part.branches = append(part.branches, conditionalBranch{test: test, invert: branchKind == "unless", body: body})
		if next, ok := strings.CutPrefix(stop, "else "); ok {
			args, branchKind = p.source, next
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
	test, tail, err := p.operand(args, 0)
	if err != nil {
		return nil, "", err
	}
	rest, ok := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\n"), "}}")
	if !ok {
		return nil, "", errors.New("invalid conditional arguments")
	}
	return &test, rest, nil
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
	if len(scope) == 0 || test.pathSource != nil || test.pathDefault != nil || (test.xmlPath == nil && test.path == nil) {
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
	if p.pathDefault != nil || p.helper != nil || p.calendar != nil || p.field == "variable" || p.field == "requestMap" || p.field == "multipart" || p.field == "parts" {
		value, err := r.operandValue(p, scope)
		return jsonTruthy(value), err
	}
	if p.operands != nil {
		return r.evaluatePredicate(p, scope)
	}
	switch p.field {
	case "pathSegments":
		return len(r.request.segments) > 0, nil
	case "constant":
		return jsonTruthy(p.constant), nil
	case "loopKey":
		item := scope[len(scope)-1-p.depth]
		if item.key == nil {
			return item.index != 0, nil
		}
		return *item.key != "", nil
	case "jsonItem":
		return jsonTruthy(scopedJSONValue(p, scope)), nil
	case "@first":
		return scope[len(scope)-1-p.depth].index == 0, nil
	case "@last":
		item := scope[len(scope)-1-p.depth]
		return item.index+1 == item.count, nil
	case "@index":
		return scope[len(scope)-1-p.depth].index != 0, nil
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
	case "xPath", "soapXPath":
		if err := r.loadBody(); err != nil {
			return false, err
		}
		return r.xmlDoc.Test(r.body, p.xmlPath, p.field == "soapXPath")
	case "jsonPath":
		doc, err := r.pathDocument(p, scope)
		if err != nil || doc.value == nil {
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
	case *templateJSONObject:
		return v != nil && (!v.requestValues || len(v.keys) > 0)
	case []any:
		return len(v) > 0
	default:
		return true
	}
}
