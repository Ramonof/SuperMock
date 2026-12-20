package rest

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

var csvLikeStart = regexp.MustCompile(`(?i)^(` + csvIdentifier + `)\s+(NOT\s+)?LIKE\s+'((?:''|[^'])*)'(?:\s+ESCAPE\s+'((?:''|[^'])+)')?`)

func (p *csvPredicateParser) like(m []string) (*csvPredicate, error) {
	p.advance(len(m[0]))
	node, err := p.likeOperand(csvColumn(m[1]), m[3])
	if err != nil {
		return nil, err
	}
	if m[4] != "" {
		escape := strings.ReplaceAll(m[4], "''", "'")
		if utf8.RuneCountInString(escape) != 1 || escape == "\x00" {
			return nil, errors.New("LIKE ESCAPE requires a single character")
		}
		node.escape, _ = utf8.DecodeRuneInString(escape)
	}
	if len(node.list) == 0 {
		if _, ok := node.likePattern(requestMetadata{}, ""); !ok {
			return nil, errors.New("invalid or oversized LIKE pattern")
		}
	}
	if m[2] != "" {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

const maxLikeBytes = 4096

// Keep the literal before each field and the final suffix. Resolve only
// these parsed references, never template syntax present in request data.
func (p *csvPredicateParser) likeOperand(column, quoted string) (*csvPredicate, error) {
	node := &csvPredicate{op: "LIKE", column: column}
	quoted = strings.ReplaceAll(quoted, "''", "'")
	literalBytes := 0
	for {
		prefix, expr, found := strings.Cut(quoted, "{{")
		literalBytes += len(prefix)
		if literalBytes > maxLikeBytes {
			return nil, errors.New("oversized LIKE pattern")
		}
		if !found {
			node.operand = prefix
			return node, nil
		}
		p.nodes++
		if p.nodes > 256 {
			return nil, errors.New("CSV filter exceeds expression complexity limit")
		}
		tail, err := likeFieldTail(expr)
		if err != nil {
			return nil, err
		}
		part, err := csvOperandPredicate("", "", "", "{{"+expr[:len(expr)-len(tail)])
		if err != nil {
			return nil, err
		}
		part.operand = prefix
		node.list = append(node.list, *part)
		quoted = tail
	}
}

// A quoted JSONPath or bracketed request key can contain "}}".
func likeFieldTail(expr string) (string, error) {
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
	return "", errors.New("unterminated LIKE template")
}

func (p csvPredicate) likeValue(meta requestMetadata) (string, bool) {
	if len(p.list) == 0 {
		return p.operand, true
	}
	var result strings.Builder
	for _, part := range p.list {
		value, ok := meta.lookup(*part.ref)
		if !ok || result.Len()+len(part.operand)+len(value) > maxLikeBytes {
			return "", false
		}
		result.WriteString(part.operand)
		result.WriteString(value)
	}
	if result.Len()+len(p.operand) > maxLikeBytes {
		return "", false
	}
	result.WriteString(p.operand)
	return result.String(), true
}

// Translate only SQL wildcards. For external engines the pattern remains a
// parameter, using a fixed escape character independent of session settings.
func (p csvPredicate) likePattern(meta requestMetadata, driver string) (string, bool) {
	value, ok := p.likeValue(meta)
	if !ok || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", false
	}
	var out strings.Builder
	if driver == "" {
		out.WriteString(`(?s)\A`)
	}
	escaped, percent := false, false
	for _, ch := range value {
		if !escaped && ch == p.escape {
			escaped = true
			continue
		}
		if !escaped && (ch == '%' || ch == '_') {
			if ch == '%' && percent {
				continue
			}
			percent = ch == '%'
			if driver != "" {
				out.WriteRune(ch)
			} else if percent {
				out.WriteString(".*")
			} else {
				out.WriteByte('.')
			}
			continue
		}
		percent, escaped = false, false
		if driver == "" {
			out.WriteString(regexp.QuoteMeta(string(ch)))
		} else {
			if ch == '!' || ch == '%' || ch == '_' || driver == "sqlserver" && ch == '[' {
				out.WriteByte('!')
			}
			out.WriteRune(ch)
		}
	}
	if driver == "" {
		out.WriteString(`\z`)
	}
	return out.String(), !escaped
}

func (p csvPredicate) bindLike(table models.CSVTable, column int, meta requestMetadata) func([]string) csvTruth {
	pattern, ok := p.likePattern(meta, "")
	if !ok {
		return func([]string) csvTruth { return csvUnknown }
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return func([]string) csvTruth { return csvUnknown }
	}
	return func(row []string) csvTruth {
		cell := table.Cell(column, row[column])
		if cell.Null() {
			return csvUnknown
		}
		if re.MatchString(cell.Text()) {
			return csvTrue
		}
		return csvFalse
	}
}
