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

type Rule struct {
	Document json.RawMessage `json:"document"`
	router   routers.Router
}

type cachedRouter struct {
	key    [32]byte
	router routers.Router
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
		rule.router = cached.router
		return nil
	}
	doc, err := openapi3.NewLoader().LoadFromData(rule.Document)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.0.") || doc.Paths == nil || doc.Paths.Len() != 1 {
		return errors.New("OpenAPI request matcher requires a single OpenAPI 3.0 operation")
	}
	if err := doc.Validate(context.Background()); err != nil {
		return err
	}
	for _, path := range doc.Paths.Map() {
		if len(path.Operations()) != 1 {
			return errors.New("expected one OpenAPI operation")
		}
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return err
	}
	slot.Store(&cachedRouter{key, router})
	rule.router = router
	return nil
}

func (rule *Rule) Matches(r *http.Request, path, escapedPath string, body []byte) bool {
	req := r.Clone(r.Context())
	req.URL.Path, req.URL.RawPath = path, escapedPath
	route, params, err := rule.router.FindRoute(req)
	if err != nil {
		return false
	}
	if len(body) == 0 {
		return true
	}
	def := route.Operation.RequestBody
	if def == nil {
		return false
	}
	media, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if (media == "application/json" || strings.HasSuffix(media, "+json")) && !json.Valid(body) {
		return true
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = nil
	input := &openapi3filter.RequestValidationInput{Request: req, Route: route, PathParams: params, Options: &openapi3filter.Options{SkipSettingDefaults: true}}
	return openapi3filter.ValidateRequestBody(req.Context(), input, def.Value) != nil
}
