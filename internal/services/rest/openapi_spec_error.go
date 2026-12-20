package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (check contractCheck) writeError(w http.ResponseWriter, status int, cause error) int {
	input := check.errorInput
	if input == nil {
		writeContractError(w, status, cause)
		return status
	}
	op := input.Route.Operation
	key := strconv.Itoa(status)
	ref := op.Responses.Value(key)
	if ref == nil && status == 400 && op.Responses.Value("422") != nil {
		status, key, ref = 422, "422", op.Responses.Value("422")
	}
	if ref == nil {
		key = key[:1] + "XX"
		ref = op.Responses.Value(key)
	}
	if ref == nil {
		key, ref = "default", op.Responses.Default()
	}
	if ref != nil && ref.Value != nil {
		content := ref.Value.Content
		order := check.errorMedia[contractMediaKey{input.Route.Path, input.Request.Method, key}]
		names := orderedMediaNames(order, slices.Collect(maps.Keys(content)))
		w.Header().Add("Vary", "Accept")
		media := models.SelectPreferredMedia(names, strings.Join(input.Request.Header.Values("Accept"), ","))
		if definition := content[media]; definition != nil {
			data, err := contractErrorBody(input.Request, media, status, cause, definition, input.Route.Spec.IsOpenAPI31OrLater())
			if err == nil {
				w.Header().Set("Content-Type", media)
				w.WriteHeader(status)
				if input.Request.Method != http.MethodHead {
					_, _ = w.Write(data)
				}
				return status
			}
		}
	}
	writeContractError(w, status, cause)
	return status
}

func contractErrorBody(req *http.Request, media string, status int, cause error, definition *openapi3.MediaType, dialect31 bool) ([]byte, error) {
	example := definition.Example
	if example == nil && len(definition.Examples) > 0 {
		names := slices.Sorted(maps.Keys(definition.Examples))
		named := definition.Examples[names[0]]
		if named == nil || named.Value == nil || named.Value.ExternalValue != "" {
			return nil, errors.New("no inline error example")
		}
		example = named.Value.Value
	} else if example == nil {
		if definition.Schema == nil || definition.Schema.Value == nil {
			return nil, errors.New("missing error example or schema")
		}
		data, err := generateSchemaExample(definition.Schema.Value, "", dialect31)
		if err != nil {
			return nil, err
		}
		var value any
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		return encodeContractBody(media, value)
	}
	message := "Request failed OpenAPI validation"
	if status >= 500 {
		message = "Response failed OpenAPI validation"
	}
	var details []string
	for _, e := range contractFailures(cause) {
		details = append(details, e.Error())
	}
	render := errorTemplate{message: message,
		status: status, details: details, remaining: maxGeneratedBytes}
	name, _, _ := mime.ParseMediaType(media)
	render.json = name == "application/json" || strings.HasSuffix(name, "+json")
	render.renderer = templateRenderer{request: newRequestMetadata(req, req.URL.Path), contract: &render, readBody: func() ([]byte, error) {
		if req.GetBody == nil {
			return nil, errors.New("request body unavailable")
		}
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		defer body.Close()
		data, err := io.ReadAll(io.LimitReader(body, maxGeneratedBytes+1))
		if len(data) > maxGeneratedBytes {
			return nil, errSampleLimit
		}
		return data, err
	}}
	value, err := render.value(example)
	if err != nil {
		return nil, err
	}
	return encodeContractBody(media, value)
}

func encodeContractBody(media string, value any) ([]byte, error) {
	name, _, _ := mime.ParseMediaType(media)
	if name != "application/json" && !strings.HasSuffix(name, "+json") {
		if text, ok := value.(string); ok {
			return []byte(text), nil
		}
		return nil, errors.New("non-JSON representation requires a string example")
	}
	body, err := json.Marshal(value)
	if len(body) > maxGeneratedBytes {
		return nil, errSampleLimit
	}
	return body, err
}

type errorTemplate struct {
	renderer  templateRenderer
	message   string
	status    int
	details   []string
	remaining int
	json      bool
}

func (t *errorTemplate) value(value any) (any, error) {
	switch v := value.(type) {
	case string:
		if t.json && v == "{{errors}}" {
			for _, detail := range t.details {
				t.remaining -= len(detail)
			}
			if t.remaining < 0 {
				return nil, errSampleLimit
			}
			return t.details, nil
		}
		out, err := t.renderer.render(v, t.remaining)
		if err != nil {
			return nil, err
		}
		t.remaining -= len(out)
		return out, nil
	case []any:
		items := make([]any, 0, len(v))
		for _, item := range v {
			result, err := t.value(item)
			if err != nil {
				return nil, err
			}
			items = append(items, result)
		}
		return items, nil
	case map[string]any:
		obj := make(map[string]any, len(v))
		for key, item := range v {
			result, err := t.value(item)
			if err != nil {
				return nil, err
			}
			obj[key] = result
		}
		return obj, nil
	default:
		return v, nil
	}
}
