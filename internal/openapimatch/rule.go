// Package openapimatch evaluates a saved request shape independently of the project's current contract.
package openapimatch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// SupportedVersion limits saved matchers and project contracts to the same OAS dialects.
func SupportedVersion(version string) bool {
	if !strings.HasPrefix(version, "3.") {
		return false
	}
	series, patch, ok := strings.Cut(version[2:], ".")
	return ok && (series == "0" || series == "1") && patch != "" && strings.Trim(patch, "0123456789") == ""
}

type Rule struct {
	// PreviousExampleKeys is used during contract synchronization only.
	PreviousExampleKeys []string        `json:"-"`
	Document            json.RawMessage `json:"document"`
	CheckParameters     bool            `json:"checkParameters,omitempty"`
	compiled            *cachedRouter
}

type cachedRouter struct {
	key        [32]byte
	router     routers.Router
	hasBody    bool
	parameters openapi3.Parameters
}

var routersByDocument [32]atomic.Pointer[cachedRouter]

func (rule *Rule) UnmarshalJSON(data []byte) error {
	type wire Rule
	var parsed wire
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return err
	}
	*rule = Rule(parsed)
	return rule.compile()
}

func (rule *Rule) compile() error {
	if len(rule.Document) == 0 || len(rule.Document) > 2<<20 {
		return errors.New("OpenAPI request matcher requires a document of at most 2 MiB")
	}
	key := sha256.Sum256(rule.Document)
	slot := &routersByDocument[int(key[0])%len(routersByDocument)]
	if cached := slot.Load(); cached != nil && cached.key == key {
		rule.compiled = cached
		return nil
	}
	doc, err := openapi3.NewLoader().LoadFromData(rule.Document)
	if err != nil {
		return err
	}
	if !SupportedVersion(doc.OpenAPI) || doc.Paths == nil || doc.Paths.Len() != 1 {
		return errors.New("OpenAPI request matcher requires a single OpenAPI 3.0 or 3.1 operation")
	}
	if err := doc.Validate(context.Background()); err != nil {
		return err
	}
	compiled := &cachedRouter{key: key}
	for _, path := range doc.Paths.Map() {
		if len(path.Operations()) != 1 {
			return errors.New("expected one OpenAPI operation")
		}
		for _, op := range path.Operations() {
			compiled.hasBody = op.RequestBody != nil
			compiled.parameters = append(openapi3.Parameters{}, op.Parameters...)
			for _, p := range path.Parameters {
				if op.Parameters.GetByInAndName(p.Value.In, p.Value.Name) == nil {
					compiled.parameters = append(compiled.parameters, p)
				}
			}
		}
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return err
	}
	compiled.router = router
	slot.Store(compiled)
	rule.compiled = compiled
	return nil
}

func (rule *Rule) NeedsBody() bool {
	return !rule.CheckParameters || rule.compiled.hasBody || len(rule.compiled.parameters) == 0
}

func (rule *Rule) HasParameters() bool {
	return len(rule.compiled.parameters) > 0
}

func (rule *Rule) Matches(r *http.Request, path, escapedPath string, body []byte) bool {
	return rule.matches(r, path, escapedPath, body, false)
}

// ValidBody checks only the operation's request body. In particular, the
// fallback accepts arbitrary path values and never validates other parameters.
func (rule *Rule) ValidBody(r *http.Request, path, escapedPath string, body []byte) bool {
	return rule.matches(r, path, escapedPath, body, true)
}

func (rule *Rule) matches(r *http.Request, path, escapedPath string, body []byte, validBody bool) bool {
	req := r.Clone(r.Context())
	req.URL.Path, req.URL.RawPath = path, escapedPath
	route, params, err := rule.compiled.router.FindRoute(req)
	if err != nil {
		return false
	}
	input := &openapi3filter.RequestValidationInput{Request: req, Route: route, PathParams: params, Options: &openapi3filter.Options{SkipSettingDefaults: true}}
	if !validBody && rule.CheckParameters && rule.HasParameters() {
		if !missingOrInvalidParameters(input, rule.compiled.parameters) {
			return false
		}
		if route.Operation.RequestBody == nil {
			return true
		}
	}
	def := route.Operation.RequestBody
	if len(body) == 0 {
		return !validBody || def == nil || !def.Value.Required
	}
	if def == nil {
		return validBody
	}
	media, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if (media == "application/json" || strings.HasSuffix(media, "+json")) && !json.Valid(body) {
		return !validBody
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = nil
	valid := openapi3filter.ValidateRequestBody(req.Context(), input, def.Value) == nil
	return valid == validBody
}

func missingOrInvalidParameters(input *openapi3filter.RequestValidationInput, parameters openapi3.Parameters) bool {
	found := false
	for _, ref := range parameters {
		p := ref.Value
		if err := openapi3filter.ValidateParameter(input.Request.Context(), input, p); err != nil {
			return true
		}
		if found || p.Required {
			found = true
			continue
		}
		// Checking an optional parameter as required distinguishes an absent value
		// using OpenAPI's own decoding for cookies, headers and exploded queries.
		required := *p
		required.Required = true
		found = openapi3filter.ValidateParameter(input.Request.Context(), input, &required) == nil
	}
	return !found
}
