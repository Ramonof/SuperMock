package rest

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/ohler55/ojg/jp"
	"github.com/ohler55/ojg/oj"
)

func cutTemplateWord(s, word string) (string, bool) {
	s = strings.TrimLeft(s, " \t\r\n")
	rest, ok := strings.CutPrefix(s, word)
	if !ok || len(rest) == 0 || !strings.ContainsRune(" \t\r\n", rune(rest[0])) {
		return "", false
	}
	return strings.TrimLeft(rest, " \t\r\n"), true
}

func parseBodyPathArgument(args, close string) (string, string, error) {
	arg, ok := cutTemplateWord(args, "request.body")
	if !ok || len(arg) < 2 || (arg[0] != '\'' && arg[0] != '"') {
		return "", "", errors.New("path helper requires request.body and a quoted expression")
	}
	return quotedTemplateArgument(arg, close)
}

func quotedTemplateArgument(arg, close string) (string, string, error) {
	quote := arg[0]
	var expression strings.Builder
	for i := 1; i < len(arg); i++ {
		switch {
		case arg[i] == quote:
			rest, closed := strings.CutPrefix(strings.TrimLeft(arg[i+1:], " \t\r\n"), close)
			if !closed {
				return "", "", errors.New("invalid path template arguments")
			}
			return expression.String(), rest, nil
		case arg[i] == '\\' && i+1 < len(arg) && (arg[i+1] == quote || arg[i+1] == '\\'):
			i++
		}
		expression.WriteByte(arg[i])
	}
	return "", "", errors.New("unclosed path template argument")
}

type templateJSONDocument struct {
	parsed      bool
	value       any
	query       any
	queryParsed bool
}

func (doc *templateJSONDocument) parse(body string) error {
	if !doc.parsed {
		doc.parsed = true
		if utf8.ValidString(body) && json.Valid([]byte(body)) {
			dec := json.NewDecoder(strings.NewReader(body))
			dec.UseNumber()
			if err := dec.Decode(&doc.value); err != nil {
				return err
			}
		}
	}
	return nil
}

func (doc *templateJSONDocument) selectValue(body string, path jp.Expr, limit int) (string, error) {
	if err := doc.parse(body); err != nil {
		return "", err
	}
	if doc.value == nil {
		return "", nil
	}
	if path.Normal() {
		value, _ := path.FirstFound(doc.value)
		if value == nil {
			return "", nil
		}
		if s, ok := value.(string); ok {
			return s, nil
		}
		data, err := json.Marshal(value)
		return string(data), err
	}
	// OJG predicates compare native numbers. Read the selected locations
	// from the original document to preserve numeric precision in the output.
	const maxResults = 4096
	locations, err := doc.locations(body, path, maxResults+1)
	if err != nil {
		return "", err
	}
	if len(locations) > maxResults {
		return "", errors.New("too many JSONPath results")
	}
	var out strings.Builder
	out.WriteByte('[')
	for i, location := range locations {
		value, _ := location.FirstFound(doc.value)
		data, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		if out.Len()+len(data)+1 > limit {
			return "", errors.New("rendered JSONPath exceeds size limit")
		}
		out.Write(data)
	}
	out.WriteByte(']')
	return out.String(), nil
}

func (doc *templateJSONDocument) locations(body string, path jp.Expr, limit int) ([]jp.Expr, error) {
	if !doc.queryParsed {
		var err error
		doc.query, err = oj.ParseString(body)
		if err != nil {
			return nil, err
		}
		doc.queryParsed = true
	}
	return path.Locate(doc.query, limit), nil
}
