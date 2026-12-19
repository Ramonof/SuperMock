package models

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Resolve textual fields individually. Translating the whole input would
// change quoted literals, abbreviations inside zone IDs and adjacent words.
func (p *datePattern) symbols(token string) []string {
	if p.locale == nil {
		return nil
	}
	switch token[0] {
	case 'M', 'L', 'e', 'c':
		if len(token) < 3 {
			return nil
		}
	case 'G':
		if p.template {
			// SimpleDateFormat uses short era names regardless of width.
			return p.locale.Names('G', 1)
		}
	case 'E', 'a':
	default:
		return nil
	}
	return p.locale.Names(token[0], len(token))
}

func symbolExpression(labels []string, fold bool) string {
	escaped := make([]string, len(labels))
	for i, label := range labels {
		escaped[i] = regexp.QuoteMeta(label)
	}
	alternatives := strings.Join(escaped, "|")
	if fold {
		return "(?i:" + alternatives + ")"
	}
	return alternatives
}

// Preserve the existing calendar, era and repeated-field consistency checks
// by passing canonical labels to the common parser.
func (p *datePattern) canonicalize(values []string) error {
	for i, token := range p.fields {
		labels := p.symbols(token)
		if values[i] == "" || len(labels) == 0 {
			continue
		}
		found := -1
		for j, label := range labels {
			if values[i] == label || p.template && strings.EqualFold(values[i], label) {
				if found != -1 {
					return errors.New("ambiguous localized date field")
				}
				found = j
			}
		}
		if found < 0 {
			return errors.New("unknown localized date field")
		}
		switch token[0] {
		case 'G':
			values[i] = []string{"BC", "AD"}[found]
		case 'a':
			values[i] = []string{"AM", "PM"}[found]
		case 'L', 'M':
			values[i] = time.Month(found + 1).String()
		default:
			values[i] = time.Weekday(found).String()
		}
		if len(token) < 4 && token[0] != 'a' && token[0] != 'G' {
			values[i] = values[i][:3]
		}
	}
	return nil
}
