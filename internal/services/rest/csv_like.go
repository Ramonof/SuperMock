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
	node, err := csvOperandPredicate(csvColumn(m[1]), "LIKE", m[3], "")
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
	if node.ref == nil {
		if _, ok := node.likePattern(requestMetadata{}, ""); !ok {
			return nil, errors.New("invalid or oversized LIKE pattern")
		}
	}
	if m[2] != "" {
		return &csvPredicate{op: "NOT", left: node}, nil
	}
	return node, nil
}

// Translate only SQL wildcards. For external engines the pattern remains a
// parameter, using a fixed escape character independent of session settings.
func (p csvPredicate) likePattern(meta requestMetadata, driver string) (string, bool) {
	value := p.operand
	if p.ref != nil {
		var found bool
		value, found = meta.lookup(*p.ref)
		if !found {
			return "", false
		}
	}
	if len(value) > 4096 || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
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
