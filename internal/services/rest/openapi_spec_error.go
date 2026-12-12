package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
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
		media := selectErrorMedia(names, strings.Join(input.Request.Header.Values("Accept"), ","))
		if definition := content[media]; definition != nil {
			data, err := contractErrorBody(input.Request, media, status, cause, definition)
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

func contractErrorBody(req *http.Request, media string, status int, cause error, definition *openapi3.MediaType) ([]byte, error) {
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
		data, err := generateSchemaExample(definition.Schema.Value)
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
	render := errorTemplate{request: newRequestMetadata(req, req.URL.Path), message: message,
		status: status, details: details, remaining: maxGeneratedBytes}
	name, _, _ := mime.ParseMediaType(media)
	render.json = name == "application/json" || strings.HasSuffix(name, "+json")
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
	request   requestMetadata
	message   string
	status    int
	details   []string
	remaining int
	json      bool
	body      *string
	document  templateJSONDocument
	xmlDoc    models.XMLTemplateDocument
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
		var out strings.Builder
		if err := t.render(&out, v, nil); err != nil {
			return nil, err
		}
		return out.String(), nil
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

func (t *errorTemplate) append(out *strings.Builder, text string) error {
	t.remaining -= len(text)
	if t.remaining < 0 {
		return errSampleLimit
	}
	out.WriteString(text)
	return nil
}

func (t *errorTemplate) render(out *strings.Builder, source string, current *string) error {
	for source != "" {
		literal, tail, found := strings.Cut(source, "{{")
		if err := t.append(out, literal); err != nil {
			return err
		}
		if !found {
			break
		}
		close := "}}"
		raw := strings.HasPrefix(tail, "{")
		if raw {
			tail, close = tail[1:], "}}}"
		}
		part := templatePart{}
		rest, isPath, err := parseBodyPath(tail, close, &part)
		if err != nil {
			return err
		}
		var expr string
		ok := true
		if !isPath {
			expr, rest, ok = strings.Cut(tail, close)
		}
		if !ok {
			return errors.New("unclosed error template expression")
		}
		source = rest
		var value string
		switch expr = strings.TrimSpace(expr); expr {
		case "#each errors":
			block, rest, ok := strings.Cut(source, "{{/each}}")
			if current != nil || !ok {
				return errors.New("invalid error loop")
			}
			for _, detail := range t.details {
				if err := t.render(out, block, &detail); err != nil {
					return err
				}
			}
			source = rest
			continue
		case "this":
			if current == nil {
				return errors.New("this requires an error loop")
			}
			value = *current
		case "message":
			value = t.message
		case "errors":
			b, err := json.Marshal(t.details)
			if err != nil {
				return err
			}
			value = string(b)
		case "response.status":
			value = strconv.Itoa(t.status)
		default:
			if !isPath {
				if err := part.parseTemplateField(expr); err != nil {
					return err
				}
			}
			switch part.field {
			case "body", "bodyAsBase64", "jsonPath", "xPath", "soapXPath":
				if t.body == nil {
					req := t.request.request
					if req.GetBody == nil {
						return errors.New("request body unavailable")
					}
					body, err := req.GetBody()
					if err != nil {
						return err
					}
					data, err := io.ReadAll(io.LimitReader(body, maxGeneratedBytes+1))
					body.Close()
					if err != nil || len(data) > maxGeneratedBytes {
						return errSampleLimit
					}
					text := string(data)
					t.body = &text
				}
				value = *t.body
				if part.field == "bodyAsBase64" {
					value = base64.StdEncoding.EncodeToString([]byte(value))
				}
				if part.field == "jsonPath" {
					value, err = t.document.selectValue(value, part.path, t.remaining)
					if err != nil {
						return err
					}
				}
				if part.xmlPath != nil {
					value, err = t.xmlDoc.Select(value, part.xmlPath, part.field == "soapXPath", t.remaining)
					if err != nil {
						return err
					}
				}
			case "csvCell", "csvRows":
				return errors.New("no data source on validation errors")
			default:
				value, _ = t.request.lookup(part)
			}
		}
		if !raw && !t.json {
			value = html.EscapeString(value)
		}
		if err := t.append(out, value); err != nil {
			return err
		}
	}
	return nil
}
