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

func isPredicateHelper(op string) bool {
	switch op {
	case "contains", "eq", "neq", "lt", "lte", "gt", "gte", "and", "or", "not":
		return true
	}
	return false
}

func predicateStart(source string) (string, string) {
	source = strings.TrimLeft(source, " \t\r\n")
	i := strings.IndexAny(source, " \t\r\n(){}")
	if i > 0 && isPredicateHelper(source[:i]) {
		if rest, ok := cutTemplateWord(source, source[:i]); ok {
			return source[:i], rest
		}
	}
	return "", ""
}

func (p *templateParser) parsePredicate(op, args, close string, depth int) (*templatePart, string, error) {
	var operands []templatePart
	for {
		p.count++
		if p.count > 4096 {
			return nil, "", errors.New("too many template expressions")
		}
		operand, tail, err := p.operand(args, depth+1)
		if err != nil {
			return nil, "", err
		}
		operands = append(operands, operand)
		next := strings.TrimLeft(tail, " \t\r\n")
		if rest, ok := strings.CutPrefix(next, close); ok {
			switch op {
			case "not":
				if len(operands) != 1 {
					return nil, "", errors.New("not requires one argument")
				}
			case "and", "or":
			default:
				if len(operands) != 2 {
					return nil, "", errors.New("comparison requires two arguments")
				}
			}
			return &templatePart{field: op, operands: operands}, rest, nil
		}
		if next == tail {
			return nil, "", errors.New("expected whitespace between helper arguments")
		}
		args = next
	}
}

// Parse one argument and leave the next delimiter to its enclosing expression.
func (p *templateParser) operand(args string, depth int) (templatePart, string, error) {
	return p.parseOperand(args, depth, false)
}

func (p *templateParser) parseOperand(args string, depth int, optionalVariable bool) (templatePart, string, error) {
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
		if tail, ok := strings.CutPrefix(strings.TrimLeft(sub, " \t\r\n"), "hostname"); ok {
			if rest, closed := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\n"), ")"); closed {
				part.field = "host"
				return part, rest, nil
			}
		}
		if name, values := calendarStart(sub); name != "" {
			call, rest, err := p.parseCalendar(name, values, ")", depth)
			part.field, part.calendar = name, call
			return part, rest, err
		}
		if name, values := templateHelperStart(sub); name != "" {
			call, rest, err := p.parseTemplateHelper(name, values, ")", depth)
			part.field, part.helper = name, call
			return part, rest, err
		}
		if op, values := predicateStart(sub); op != "" {
			comparison, rest, err := p.parsePredicate(op, values, ")", depth)
			if err != nil {
				return part, "", err
			}
			return *comparison, rest, nil
		}
		tail, found, err := p.parseBodyPath(sub, ")", &part, depth)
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
	if root, key, ok := strings.Cut(expr, "."); ok && (root == "request" || root == "originalRequest") && (key == "query" || key == "headers" || key == "cookies") {
		return templatePart{field: "requestMap", key: key}, args[end:], nil
	}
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
			if optionalVariable && p.absentVariable(expr) {
				return templatePart{field: "absentVariable", key: expr}, args[end:], nil
			}
			return part, "", err
		}
	}
	return part, args[end:], nil
}

func (r *templateRenderer) evaluatePredicate(p templatePart, scope []loopItem) (bool, error) {
	if len(scope) > 0 {
		if err := r.loopStep(); err != nil {
			return false, err
		}
	}
	switch p.field {
	case "not":
		v, err := r.conditionValue(&p.operands[0], scope)
		return !v, err
	case "and", "or":
		for i := range p.operands {
			if len(scope) > 0 {
				if err := r.loopStep(); err != nil {
					return false, err
				}
			}
			v, err := r.conditionValue(&p.operands[i], scope)
			if err != nil {
				return false, err
			}
			if (p.field == "or" && v) || (p.field == "and" && !v) {
				return v, nil
			}
		}
		return p.field == "and", nil
	}
	left, err := r.operandValue(p.operands[0], scope)
	if err != nil {
		return false, err
	}
	right, err := r.operandValue(p.operands[1], scope)
	if err != nil {
		return false, err
	}
	if p.field == "contains" {
		switch haystack := left.(type) {
		case string:
			needle, ok := right.(string)
			r.steps += 1 + len(haystack)/1024
			if r.steps > 65536 {
				return false, errors.New("contains exceeds template work limit")
			}
			return ok && strings.Contains(haystack, needle), nil
		case []any:
			for _, entry := range haystack {
				equal, err := r.templateEqual(entry, right, true)
				if equal || err != nil {
					return equal, err
				}
			}
		}
		return false, nil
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
	if p.calendar != nil {
		return r.calendarValue(p.calendar, scope)
	}
	if p.helper != nil {
		return r.helperValue(p.helper, scope, maxTemplateOutput)
	}
	if p.operands != nil {
		return r.evaluatePredicate(p, scope)
	}
	switch p.field {
	case "multipart":
		return r.multipartBoundary() != "", nil
	case "csvRows":
		return r.dataItems()
	case "parts":
		return r.partReference(p)
	case "previousValue":
		if r.previousValue == nil {
			return nil, nil
		}
		return *r.previousValue, nil
	case "variable":
		return r.variableValue(p), nil
	case "constant":
		return p.constant, nil
	case "jsonItem":
		return scopedJSONValue(p, scope), nil
	case "@first", "@last":
		return r.truth(p, scope)
	case "@index":
		return json.Number(strconv.Itoa(scope[len(scope)-1-p.depth].index)), nil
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
	case "requestMap":
		return r.requestMap(p.key, 4096)
	case "pathSegments":
		segments := r.request.segments
		if len(segments) > 4096 || len(segments) > 65536-r.steps {
			return nil, errors.New("too many request path segments")
		}
		r.steps += len(segments)
		items := make([]any, len(segments))
		for i, v := range segments {
			items[i] = v
		}
		return items, nil
	case "query", "headers", "cookies", "segment", "pathParameter", "clientIp":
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
		if p.pathExpr != nil {
			path, err := r.dynamicJSONPath(*p.pathExpr, scope)
			if err != nil {
				return nil, err
			}
			p.path = path
		}
		doc, err := r.pathDocument(p, scope)
		if err != nil {
			return nil, err
		}
		if doc.value == nil || p.pathDefault != nil && missingPathPrefix(doc.value, p.path) {
			return r.jsonPathFallback(p, scope)
		}
		if p.path.Normal() {
			v, _ := p.path.FirstFound(doc.value)
			if v == nil {
				return r.jsonPathFallback(p, scope)
			}
			return v, nil
		}
		hits, err := doc.locations(p.path, 4097)
		if err != nil {
			return nil, err
		}
		if len(hits) > 4096 {
			return nil, errors.New("too many JSONPath results")
		}
		items := make([]any, len(hits))
		for i, hit := range hits {
			items[i], _ = hit.FirstFound(doc.value)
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
