package rest

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

var csvLikeStart = regexp.MustCompile(`(?i)^(NOT\s+)?LIKE\s+`)
var csvLikeEscape = regexp.MustCompile(`(?i)^ESCAPE\s+'((?:''|[^'])+)'`)

func (p *csvPredicateParser) like(column csvColumn, m []string) (*csvPredicate, error) {
	p.advance(len(m[0]))
	var node *csvPredicate
	if pattern := p.textExpression(0); pattern != nil {
		if pattern.column != "" {
			return nil, errors.New("LIKE pattern cannot depend on source columns")
		}
		node = &csvPredicate{op: "LIKE", column: column, patternText: pattern}
	} else {
		if !strings.HasPrefix(p.rest, "'") && !strings.HasPrefix(p.rest, "{{") {
			return nil, errors.New("LIKE requires a quoted pattern or request field")
		}
		var err error
		node, err = p.simpleOperand(column, "LIKE")
		if err != nil {
			return nil, err
		}
		if node == nil {
			return nil, errors.New("invalid LIKE pattern")
		}
	}
	if suffix := csvLikeEscape.FindStringSubmatch(p.rest); suffix != nil {
		p.advance(len(suffix[0]))
		escape := strings.ReplaceAll(suffix[1], "''", "'")
		if utf8.RuneCountInString(escape) != 1 || escape == "\x00" {
			return nil, errors.New("LIKE ESCAPE requires a single character")
		}
		node.escape, _ = utf8.DecodeRuneInString(escape)
	}
	if !node.dynamicOperand() && !node.patternText.variablePattern() {
		if _, ok := node.likePattern(requestMetadata{}, ""); !ok {
			return nil, errors.New("invalid or oversized LIKE pattern")
		}
	}
	if m[1] != "" {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

// A constant pattern can be validated at parse time. NULL propagates
// UNKNOWN at execution, just like a missing request field.
func (s *csvString) variablePattern() bool {
	if s == nil {
		return false
	}
	if s.value != nil {
		return s.value.op == "NULL" || s.value.dynamicOperand()
	}
	for _, term := range s.terms {
		if term.variablePattern() {
			return true
		}
	}
	return false
}

const maxLikeBytes = 4096

// Translate only SQL wildcards. For external engines the pattern remains a
// parameter, using a fixed escape character independent of session settings.
func (p csvPredicate) likePattern(meta requestMetadata, driver string) (string, bool) {
	value, ok := p.operandValue(meta)
	if p.patternText != nil {
		v := p.patternText.bind(models.CSVTable{}, meta)(nil)
		value, ok = v.Text(), !v.Null()
	}
	if !ok || len(value) > maxLikeBytes || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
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

func (p csvPredicate) bindLike(readLeft csvCellReader, meta requestMetadata) func([]string) csvTruth {
	pattern, ok := p.likePattern(meta, "")
	if !ok {
		return func([]string) csvTruth { return csvUnknown }
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return func([]string) csvTruth { return csvUnknown }
	}
	return func(row []string) csvTruth {
		cell := readLeft(row)
		if cell.Null() {
			return csvUnknown
		}
		if re.MatchString(cell.Text()) {
			return csvTrue
		}
		return csvFalse
	}
}
