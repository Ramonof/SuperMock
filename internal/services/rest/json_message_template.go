package rest

import (
	"encoding/json"
	"errors"
	"net/http"
)

// ValidateMessageTemplate checks the shared template grammar without assuming
// a particular request or evaluating branches that depend on its contents.
func ValidateMessageTemplate(source string) error {
	_, err := parseRequestTemplate(source)
	return err
}

// RenderMessageTemplate uses the normal request helpers with protobuf JSON
// substitution rules. Values inside JSON strings are escaped as string content.
func RenderMessageTemplate(source string, request *http.Request, body []byte) ([]byte, error) {
	renderer := templateRenderer{request: newRequestMetadata(request, request.URL.Path), body: string(body),
		bodyRead: true, jsonOutput: &jsonStringState{}}
	text, err := renderer.render(source, maxTemplateOutput)
	if err != nil {
		return nil, err
	}
	result := []byte(text)
	if !json.Valid(result) {
		return nil, errors.New("rendered response is not valid JSON")
	}
	return result, nil
}

// Literal fragments can span block boundaries. Generated values are complete
// JSON tokens or escaped string content, so only literals change this state.
type jsonStringState struct{ quoted, escaped bool }

func (s *jsonStringState) literal(text string) {
	for i := 0; i < len(text); i++ {
		switch {
		case s.escaped:
			s.escaped = false
		case text[i] == '\\' && s.quoted:
			s.escaped = true
		case text[i] == '"':
			s.quoted = !s.quoted
		}
	}
}

func (r *templateRenderer) jsonSubstitution(p templatePart, scope []loopItem, limit int) (string, error) {
	if r.jsonOutput.quoted {
		if r.jsonOutput.escaped {
			return "", errors.New("template expression splits a JSON escape")
		}
		value, err := r.value(p, scope, limit)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		return string(data[1 : len(data)-1]), nil
	}
	if p.field == "formatJson" || p.field == "jsonRemove" || isJSONEditBlock(p.field) {
		return r.value(p, scope, limit)
	}
	if p.field == "body" {
		return r.body, nil
	}
	if p.field == "jsonPath" && !p.hasPathArguments() && !p.path.Normal() {
		doc, err := r.pathDocument(p, scope)
		if err != nil {
			return "", err
		}
		selected, err := doc.selectValue(p.path, limit)
		if err == nil && selected == "" {
			return "[]", nil
		}
		return selected, err
	}
	value, err := r.operandValue(p, scope)
	if err != nil {
		return "", err
	}
	if !sampleFits(value, &limit) {
		return "", errors.New("rendered template exceeds size limit")
	}
	data, err := json.Marshal(plainTemplateJSON(value))
	return string(data), err
}
