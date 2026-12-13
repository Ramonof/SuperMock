package rest

import (
	"encoding/json"
	"errors"
	"strings"
)

func templateFormatStyle(v any) (bool, error) {
	switch v {
	case "pretty":
		return true, nil
	case "compact":
		return false, nil
	}
	return false, errors.New("format must be pretty or compact")
}

func (r *templateRenderer) prettyFormat(call *templateHelperCall, scope []loopItem) (bool, error) {
	part, ok := call.options["format"]
	if !ok {
		return true, nil
	}
	style, err := r.operandValue(part, scope)
	if err != nil {
		return false, err
	}
	return templateFormatStyle(style)
}

func (r *templateRenderer) formatJSON(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	pretty, err := r.prettyFormat(call, scope)
	if err != nil {
		return "", err
	}
	var value any
	if len(call.args) == 0 {
		value, err = r.renderJSONBlock(call.body, scope)
	} else if call.args[0].collection {
		value, _ = r.request.lookup(call.args[0])
	} else {
		value, err = r.operandValue(call.args[0], scope)
	}
	if err != nil {
		return "", err
	}
	if input, ok := value.(string); ok {
		if err := r.checkJSONInput(input); err != nil {
			return "", err
		}
		var doc templateJSONDocument
		if err = doc.parse(input); err != nil {
			return "", err
		}
		if doc.value == nil && strings.Trim(input, " \t\r\n") != "null" {
			return "", errors.New("formatJson requires valid JSON")
		}
		value = doc.value
	} else if value == nil {
		return "", errors.New("formatJson requires JSON input")
	}
	return writeTemplateJSON(value, pretty, limit)
}

func (r *templateRenderer) renderJSONBlock(body []templatePart, scope []loopItem) (string, error) {
	var inner strings.Builder
	outer := r.jsonOutput
	r.jsonOutput = &jsonStringState{}
	defer func() { r.jsonOutput = outer }()
	err := r.write(&inner, body, scope, maxTemplateOutput)
	return inner.String(), err
}

// Jackson's default pretty printer indents objects and keeps arrays inline.
type templateJSONWriter struct {
	out    strings.Builder
	limit  int
	pretty bool
	err    error
}

func writeTemplateJSON(value any, pretty bool, limit int) (string, error) {
	w := templateJSONWriter{pretty: pretty, limit: limit}
	w.value(value, 0)
	if w.err != nil {
		return "", w.err
	}
	return w.out.String(), nil
}

func (w *templateJSONWriter) text(s string) {
	if w.err != nil {
		return
	}
	if len(s) > w.limit-w.out.Len() {
		w.err = errors.New("formatted JSON exceeds size limit")
		return
	}
	w.out.WriteString(s)
}

func (w *templateJSONWriter) newline(depth int) {
	if w.pretty {
		if 1+2*depth > w.limit-w.out.Len() {
			w.err = errors.New("formatted JSON exceeds size limit")
			return
		}
		w.text("\n")
		w.text(strings.Repeat("  ", depth))
	}
}

func (w *templateJSONWriter) space() {
	if w.pretty {
		w.text(" ")
	}
}

func (w *templateJSONWriter) value(value any, depth int) {
	if w.err != nil {
		return
	}
	switch v := value.(type) {
	case *templateJSONObject:
		w.text("{")
		for i, key := range v.keys {
			if w.err != nil {
				return
			}
			if i > 0 {
				w.text(",")
			}
			w.newline(depth + 1)
			w.value(key, depth+1)
			w.space()
			w.text(":")
			w.space()
			w.value(v.fields[key], depth+1)
		}
		if len(v.keys) > 0 {
			w.newline(depth)
		} else {
			w.space()
		}
		w.text("}")
	case []any:
		w.text("[")
		w.space()
		for i, item := range v {
			if w.err != nil {
				return
			}
			if i > 0 {
				w.text(",")
				w.space()
			}
			w.value(item, depth)
		}
		if len(v) > 0 {
			w.space()
		}
		w.text("]")
	default:
		if s, ok := value.(string); ok && len(s)+2 > w.limit-w.out.Len() {
			w.err = errors.New("formatted JSON exceeds size limit")
			return
		}
		encoded, err := json.Marshal(v)
		if err != nil {
			w.err = err
			return
		}
		w.text(string(encoded))
	}
}
