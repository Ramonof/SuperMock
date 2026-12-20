package rest

import (
	"errors"
	"strings"
)

// A quoted JSONPath or bracketed request key can contain "}}".
func csvFieldTail(expr string) (string, error) {
	if args, ok := cutTemplateWord(expr, "jsonPath"); ok {
		_, tail, err := parseBodyPathArgument(args, "}}")
		return tail, err
	}
	for {
		i := strings.IndexAny(expr, "[}")
		if i < 0 {
			break
		}
		if expr[i] == '}' {
			if tail, ok := strings.CutPrefix(expr[i:], "}}"); ok {
				return tail, nil
			}
			break
		}
		_, tail, ok := strings.Cut(expr[i:], "]")
		if !ok {
			break
		}
		expr = tail
	}
	return "", errors.New("unterminated data template")
}

type csvValuePart struct {
	prefix string
	ref    *templatePart
}

func csvReference(expression string) (*templatePart, error) {
	if args, ok := cutTemplateWord(expression, "jsonPath"); ok {
		return csvJSONPath(args)
	}
	var field templatePart
	if field.parseRequestField(expression) != nil {
		return nil, errors.New("expected a request field or scalar JSONPath")
	}
	return &field, nil
}

// Templates are compiled inside a single SQL literal. No substituted
// request value can introduce a quote, operator or new template.
func (p *csvPredicateParser) scalarOperand(column csvColumn, op, quoted, literal string) (*csvPredicate, error) {
	node := &csvPredicate{column: column, op: op, operand: literal}
	if literal != "" {
		return node, nil
	}
	quoted = strings.ReplaceAll(quoted, "''", "'")
	literalSize := 0
	for {
		prefix, expr, found := strings.Cut(quoted, "{{")
		literalSize += len(prefix)
		if op == "LIKE" && literalSize > maxLikeBytes {
			return nil, errors.New("oversized LIKE pattern")
		}
		if !found {
			node.operand = prefix
			return node, nil
		}
		tail, err := csvFieldTail(expr)
		if err != nil {
			return nil, err
		}
		ref, err := csvReference(expr[:len(expr)-len(tail)-2])
		if err != nil {
			return nil, err
		}
		if prefix == "" && tail == "" && len(node.parts) == 0 {
			node.ref = ref
			return node, nil
		}
		p.nodes++
		if p.nodes > 256 {
			return nil, errors.New("CSV filter exceeds expression complexity limit")
		}
		node.parts = append(node.parts, csvValuePart{prefix: prefix, ref: ref})
		quoted = tail
	}
}

func (p csvPredicate) dynamicOperand() bool { return p.ref != nil || len(p.parts) > 0 }

func (p csvPredicate) operandValue(meta requestMetadata) (string, bool) {
	if p.ref != nil {
		v, ok := meta.lookup(*p.ref)
		return v, ok && (p.op != "LIKE" || len(v) <= maxLikeBytes)
	}
	if len(p.parts) == 0 {
		return p.operand, true
	}
	// Bound expansion independently of the body limit. A single field
	// above still supports a whole request body and its Base64 encoding.
	limit := 64 << 10
	if p.op == "LIKE" {
		limit = maxLikeBytes
	}
	var out strings.Builder
	for _, part := range p.parts {
		value, ok := meta.lookup(*part.ref)
		if !ok || out.Len()+len(part.prefix)+len(value) > limit {
			return "", false
		}
		out.WriteString(part.prefix)
		out.WriteString(value)
	}
	if out.Len()+len(p.operand) > limit {
		return "", false
	}
	out.WriteString(p.operand)
	return out.String(), true
}

// Only a single field is legal outside quotes. Bind it just as we bind a
// quoted field, without treating the resulting text as part of the query.
func (p *csvPredicateParser) takeReference() (*templatePart, error) {
	expr, ok := strings.CutPrefix(p.rest, "{{")
	if !ok {
		return nil, errors.New("expected a request field")
	}
	tail, err := csvFieldTail(expr)
	if err != nil {
		return nil, err
	}
	ref, err := csvReference(expr[:len(expr)-len(tail)-2])
	if err != nil {
		return nil, err
	}
	p.advance(len(p.rest) - len(tail))
	return ref, nil
}

func (p *csvPredicateParser) simpleOperand(column csvColumn, op string) (*csvPredicate, error) {
	if strings.HasPrefix(p.rest, "{{") {
		ref, err := p.takeReference()
		if err != nil {
			return nil, err
		}
		return &csvPredicate{op: op, column: column, ref: ref}, nil
	}
	m := csvScalar.FindStringSubmatch(p.rest)
	if m == nil {
		return nil, nil
	}
	p.advance(len(m[0]))
	return p.scalarOperand(column, op, m[1], m[2])
}
