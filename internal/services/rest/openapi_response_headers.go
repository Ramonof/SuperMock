package rest

import (
	"fmt"
	"net/http"
)

func (c *importComponents) contractResponseHeaders(path, method, status string, response *importResponse) (map[string]string, error) {
	if len(response.Headers) == 0 {
		return nil, nil
	}
	item, err := c.schemaPath(path)
	if err != nil {
		return nil, err
	}
	op := item.GetOperation(method)
	if op == nil || op.Responses.Value(status) == nil || op.Responses.Value(status).Value == nil {
		return nil, fmt.Errorf("unresolved response %s", status)
	}
	definitions := op.Responses.Value(status).Value.Headers
	headers := make(map[string]string)
	for name, raw := range response.Headers {
		canonical := http.CanonicalHeaderKey(name)
		// The representation chooses Content-Type. The HTTP transport owns framing.
		switch canonical {
		case "Content-Type", "Content-Length", "Transfer-Encoding", "Connection", "Trailer":
			continue
		}
		h, err := readImportComponent(raw, "headers", c.Headers, &c.resolvedHeaders)
		if err != nil {
			return nil, fmt.Errorf("response header %q: %w", name, err)
		}
		if !h.Required && h.Example == nil && len(h.Examples) == 0 {
			continue
		}
		ref := definitions[name]
		if ref == nil || ref.Value == nil {
			return nil, fmt.Errorf("unresolved response header %q", name)
		}
		parameter := *h
		parameter.Name = name
		sample, err := c.sampleParameter(&parameter, &ref.Value.Parameter)
		if err != nil {
			return nil, fmt.Errorf("response header %q: %w", name, err)
		}
		value, err := serializeHeaderParameter(&parameter, sample)
		if err != nil {
			return nil, fmt.Errorf("response header %q: %w", name, err)
		}
		if _, exists := headers[canonical]; exists {
			return nil, fmt.Errorf("duplicate response header %q", name)
		}
		headers[canonical] = value
	}
	return headers, nil
}
