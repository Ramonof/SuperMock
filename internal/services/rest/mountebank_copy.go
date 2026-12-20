package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mountebank"
	"golang.org/x/net/http/httpguts"
)

// Keep copy rules on the response, so different steps in a cycle may use
// different selectors without changing the conditions for choosing a stub.
type mbCopyResponse struct {
	Type   string            `json:"type"`
	Body   string            `json:"body"`
	Status string            `json:"statusCode,omitempty"`
	Copies []mountebank.Copy `json:"copy"`
}

func (r mbResponseEntry) step(defaults mbResponse) (models.ResponseStep, error) {
	delay, copies, err := r.behaviors()
	if err != nil {
		return models.ResponseStep{}, err
	}
	response := *r.Is
	var status string
	if len(copies) > 0 && len(response.StatusCode) > 0 && response.StatusCode[0] == '"' {
		if json.Unmarshal(response.StatusCode, &status) != nil || status == "" {
			return models.ResponseStep{}, errors.New("expected a statusCode token")
		}
		response.StatusCode = nil
	}
	step, err := response.step(defaults, len(copies) > 0)
	step.Delay = delay
	if err != nil || len(copies) == 0 {
		return step, err
	}
	cfg := mbCopyResponse{Type: step.Type, Body: *step.Body, Status: status, Copies: copies}
	data, err := json.Marshal(cfg)
	if err != nil {
		return step, err
	}
	step.Type = "mountebank"
	*step.Body = string(data)
	return step, nil
}

func parseMBCopy(source string) (mbCopyResponse, mountebank.CopyPlan, error) {
	var cfg mbCopyResponse
	var plan mountebank.CopyPlan
	raw := []byte(source)
	if !json.Valid(raw) || decodeMB(raw, &cfg) != nil || len(cfg.Body) > maxTemplateOutput {
		return cfg, plan, errors.New("invalid Mountebank copy configuration")
	}
	switch cfg.Type {
	case "text", "base64":
	case "json":
		if !json.Valid([]byte(cfg.Body)) {
			return cfg, plan, errors.New("invalid Mountebank JSON response")
		}
	default:
		return cfg, plan, errors.New("unsupported Mountebank copy response type")
	}
	for _, rule := range cfg.Copies {
		if rule.Lookup != nil && !models.ValidCSVSourceName(rule.Lookup.Source) {
			return cfg, plan, errors.New("expected a project CSV source name")
		}
	}
	plan, err := mountebank.CompileCopies(cfg.Copies)
	if err != nil {
		return cfg, plan, err
	}
	if cfg.Status != "" && !cfg.containsToken(cfg.Status) {
		return cfg, plan, errors.New("statusCode requires a matching copy token")
	}
	if cfg.Type == "base64" && !cfg.containsToken(cfg.Body) {
		if _, err := base64.StdEncoding.DecodeString(cfg.Body); err != nil {
			return cfg, plan, errors.New("invalid binary response body")
		}
	}
	return cfg, plan, nil
}

func (cfg mbCopyResponse) containsToken(value string) bool {
	for _, rule := range cfg.Copies {
		if strings.Contains(value, rule.Into) {
			return true
		}
	}
	return false
}

func (s *Rest) renderMBCopy(stub *models.RestStub, req *http.Request, path string, project int) error {
	cfg, plan, err := parseMBCopy(stub.ResponseBody)
	if err != nil {
		return err
	}
	copies, err := plan.Select(req, path, func() ([]byte, error) { return peekRequestBody(req, 1<<20) }, s.mbLookupRows(req.Context(), project))
	if err != nil {
		return err
	}
	if cfg.Status != "" {
		limit := 1024
		raw, err := copies.Apply(cfg.Status, &limit)
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(raw)
		if err != nil || len(raw) != 3 || n < 200 || n > 599 {
			return errors.New("invalid copied HTTP status")
		}
		stub.ResponseStatus = n
	}
	var headers responseHeaders
	if stub.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(stub.ResponseHeaders), &headers); err != nil {
			return err
		}
	}
	body, err := cfg.renderBody(copies)
	if err != nil {
		return err
	}
	length := len(body)
	if cfg.Type == "base64" {
		data, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			return errors.New("invalid copied binary response")
		}
		length = len(data)
	}
	remaining := 64 << 10
	rendered := make(responseHeaders, len(headers))
	for name, values := range headers {
		key := http.CanonicalHeaderKey(name)
		if protectedMBHeader(key) {
			remaining -= len(name)
		} else {
			replaced, err := copies.Apply(name, &remaining)
			if err != nil || !httpguts.ValidHeaderFieldName(replaced) {
				return errInvalidRenderedHeader
			}
			key = http.CanonicalHeaderKey(replaced)
			if protectedMBHeader(key) || (key == "Content-Type" && len(values) > 1) {
				return errInvalidRenderedHeader
			}
		}
		if _, exists := rendered[key]; exists {
			return errInvalidRenderedHeader
		}
		rendered[key] = values
		for i, v := range values {
			if i > 0 {
				remaining -= len(key)
			}
			if key == "Content-Length" {
				values[i] = strconv.Itoa(length)
				remaining -= len(values[i])
			} else {
				values[i], err = copies.Apply(v, &remaining)
				if err != nil {
					return err
				}
			}
			if remaining < 0 || !httpguts.ValidHeaderFieldValue(values[i]) {
				return errInvalidRenderedHeader
			}
		}
	}
	if headers != nil {
		data, _ := json.Marshal(rendered)
		stub.ResponseHeaders = string(data)
	}
	stub.ResponseBody, stub.Type = body, cfg.Type
	return nil
}

// Do not allow request data to introduce or rename framing and connection fields.
func protectedMBHeader(name string) bool {
	switch name {
	case "Host", "Content-Length", "Connection", "Keep-Alive", "Transfer-Encoding", "Te", "Trailer",
		"Upgrade", "Proxy-Connection", "Proxy-Authenticate", "Proxy-Authorization", "Expect":
		return true
	}
	return false
}

func (cfg mbCopyResponse) renderBody(copies mountebank.Replacements) (string, error) {
	remaining := maxTemplateOutput
	if cfg.Type != "json" {
		return copies.Apply(cfg.Body, &remaining)
	}

	// Preserve key order, numeric precision and unmodified strings. The
	// decoder identifies complete JSON tokens, including escaped quotes.
	dec := json.NewDecoder(strings.NewReader(cfg.Body))
	dec.UseNumber()
	var out strings.Builder
	start := 0
	for {
		before := int(dec.InputOffset())
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		original, ok := token.(string)
		if !ok {
			continue
		}
		end := int(dec.InputOffset())
		updated, err := copies.Apply(original, &remaining)
		if err != nil {
			return "", err
		}
		if original == updated {
			continue
		}
		// Locate the opening quote after the previous token or separator.
		pos := before + strings.IndexByte(cfg.Body[before:end], '"')
		data, err := json.Marshal(updated)
		if err != nil {
			return "", err
		}
		if len(data)+pos-start > maxTemplateOutput-out.Len() {
			return "", errors.New("copied JSON response exceeds size limit")
		}
		out.WriteString(cfg.Body[start:pos])
		out.Write(data)
		start = end
	}
	if start == 0 {
		return cfg.Body, nil
	}
	if len(cfg.Body)-start > maxTemplateOutput-out.Len() {
		return "", errors.New("copied JSON response exceeds size limit")
	}
	out.WriteString(cfg.Body[start:])
	check := json.NewDecoder(strings.NewReader(out.String()))
	check.UseNumber()
	if !uniquePattern(check, 0) {
		return "", errors.New("copy produced duplicate JSON keys")
	}
	return out.String(), nil
}
