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
	if !strings.HasPrefix(p.rest, "'") && !strings.HasPrefix(p.rest, "{{") {
		return nil, errors.New("LIKE requires a quoted pattern or request field")
	}
	node, err := p.simpleOperand(column, "LIKE")
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, errors.New("invalid LIKE pattern")
	}
	if suffix := csvLikeEscape.FindStringSubmatch(p.rest); suffix != nil {
		p.advance(len(suffix[0]))
		escape := strings.ReplaceAll(suffix[1], "''", "'")
		if utf8.RuneCountInString(escape) != 1 || escape == "\x00" {
			return nil, errors.New("LIKE ESCAPE requires a single character")
		}
		node.escape, _ = utf8.DecodeRuneInString(escape)
	}
	if !node.dynamicOperand() {
		if _, ok := node.likePattern(requestMetadata{}, ""); !ok {
			return nil, errors.New("invalid or oversized LIKE pattern")
		}
	}
	if m[1] != "" {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

const maxLikeBytes = 4096

// Translate only SQL wildcards. For external engines the pattern remains a
// parameter, using a fixed escape character independent of session settings.
func (p csvPredicate) likePattern(meta requestMetadata, driver string) (string, bool) {
	value, ok := p.operandValue(meta)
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
		cell := p.columnOps.cell(table, column, row)
		if cell.Null() {
			return csvUnknown
		}
		if re.MatchString(cell.Text()) {
			return csvTrue
		}
		return csvFalse
	}
}
