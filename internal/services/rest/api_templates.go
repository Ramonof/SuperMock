package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type templateStore interface {
	ListAPITemplates(context.Context) (models.TemplateCatalogue, error)
	APITemplate(context.Context, string) (models.APITemplate, error)
	UpdateAPITemplates(context.Context, string, []models.APITemplate, []string) error
}

func (s *Rest) RegisterAPITemplates(api *mux.Router, domain string) {
	if domain == "" {
		domain = "mock.localhost"
	}
	handler := func(w http.ResponseWriter, r *http.Request) { s.apiTemplates(w, r, strings.TrimSuffix(domain, ".")) }
	api.HandleFunc("/api-templates", handler).Methods("GET", "OPTIONS")
	api.HandleFunc("/api-templates/sync", handler).Methods("POST", "OPTIONS")
	api.HandleFunc("/api-templates/{slug}/preview", handler).Methods("GET", "OPTIONS").Name("api-template-preview")
	api.HandleFunc("/api-templates/{slug}/projects", handler).Methods("POST", "OPTIONS")
	api.HandleFunc("/api-templates/{slug}", handler).Methods("GET", "OPTIONS")
}

func (s *Rest) apiTemplates(w http.ResponseWriter, r *http.Request, domain string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	p, ok := utils.PrincipalFromContext(r.Context())
	if !ok || p.Role != "admin" && (p.Role != "user" || p.UserID <= 0) {
		http.Error(w, "authentication required", 401)
		return
	}
	store, ok := s.stubSaver.(templateStore)
	if !ok {
		http.Error(w, "catalogue unavailable", 503)
		return
	}
	if r.Method == http.MethodPost && mux.Vars(r)["slug"] == "" {
		if p.Role != "admin" && p.Workspace == "" {
			http.Error(w, "workspace administrator required", 403)
			return
		}
		syncTemplates(w, r, store)
		return
	}
	if slug := mux.Vars(r)["slug"]; slug != "" {
		item, err := lookupAPITemplate(r.Context(), store, slug)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "cannot read template", 500)
			return
		}
		_, summary, err := item.Encode()
		if err != nil {
			http.Error(w, "cannot read template", 500)
			return
		}
		tag := fmt.Sprintf("%q", summary.Digest)
		if r.Method == http.MethodPost {
			if match := r.Header.Get("If-Match"); match != "" && match != tag {
				http.Error(w, "template changed", 412)
				return
			}
			// Browser clients can pin a version without requiring an
			// additional cross-origin request header.
			var hostname string
			if r.ContentLength != 0 {
				var body struct {
					Digest   string `json:"digest"`
					Hostname string `json:"hostname"`
				}
				d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
				d.DisallowUnknownFields()
				if d.Decode(&body) != nil || body.Digest == "" || d.Decode(new(any)) != io.EOF {
					http.Error(w, "expected template digest", 400)
					return
				}
				hostname = strings.ToLower(body.Hostname)
				if hostname != "" && (!models.ValidMockLabel(hostname) || len(domain)+1+len(hostname) > 253) {
					http.Error(w, "expected a single DNS label for hostname", 400)
					return
				}
				if body.Digest != summary.Digest {
					http.Error(w, "template changed", 412)
					return
				}
			}
			name, ok := wireProjectName(w, r)
			if !ok {
				return
			}
			stubs, err := compileAPITemplate(r.Context(), &item)
			if err != nil {
				http.Error(w, "stored template cannot be instantiated", 422)
				return
			}
			var docs *models.WireDocuments
			if item.OpenAPI != "" {
				docs = &models.WireDocuments{OpenAPI: &models.WireDocument{Data: []byte(item.OpenAPI)}}
			}
			s.saveWireProject(w, r, p, name, hostname, stubs, docs)
			return
		}
		w.Header().Set("ETag", tag)
		if mux.CurrentRoute(r).GetName() == "api-template-preview" {
			preview, err := previewAPITemplate(item, summary)
			if err != nil {
				http.Error(w, "cannot preview template", 500)
				return
			}
			writeJSON(w, preview)
			return
		}
		writeJSON(w, item)
		return
	}
	list, err := store.ListAPITemplates(r.Context())
	if err != nil {
		http.Error(w, "cannot read catalogue", 500)
		return
	}
	if r.URL.Query().Get("includeBuiltins") == "true" {
		library, err := builtinTemplates()
		if err != nil {
			http.Error(w, "cannot load built-in templates", 500)
			return
		}
		// The revision applies only to the editable workspace catalogue.
		list.Templates = append(list.Templates, library.summaries...)
	}
	writeJSON(w, list)
}

var templateSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

func templateText(text string, limit int) bool {
	return text != "" && len(text) <= limit && strings.TrimSpace(text) == text && strings.IndexFunc(text, unicode.IsControl) < 0
}

func validTemplateLogo(logo *models.TemplateLogo) bool {
	if logo == nil {
		return true
	}
	if len(logo.Data) == 0 || len(logo.Data) > 1<<20 {
		return false
	}
	switch logo.ContentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return http.DetectContentType(logo.Data) == logo.ContentType
	case "image/svg+xml":
		// Logos are stored and returned only as base64 in JSON, never as an
		// executable document on the application's origin.
		var svg struct {
			XMLName xml.Name `xml:"svg"`
		}
		return xml.Unmarshal(logo.Data, &svg) == nil
	}
	return false
}

func compileAPITemplate(ctx context.Context, item *models.APITemplate) ([]models.RestStub, error) {
	if !templateSlug.MatchString(strings.TrimPrefix(item.Slug, builtinPrefix)) || !templateText(item.Name, 512) || len(item.Description) > 4096 || strings.ContainsRune(item.Description, 0) || len(item.Tags) > 64 || !validTemplateLogo(item.Logo) {
		return nil, errors.New("invalid template metadata or logo")
	}
	for _, tag := range item.Tags {
		if !templateText(tag, 128) {
			return nil, errors.New("invalid template tag")
		}
	}
	switch item.Type {
	case "REST":
		if len(item.OpenAPI) == 0 || len(item.OpenAPI) > 2<<20 || !utf8.ValidString(item.OpenAPI) {
			return nil, errors.New("expected an OpenAPI document up to 2 MiB")
		}
		if _, err := compileContract(ctx, item.OpenAPI, false); err != nil {
			return nil, errors.New("invalid OpenAPI 3.0 or 3.1 document")
		}
	case "Unstructured":
		if item.OpenAPI != "" {
			return nil, errors.New("only REST templates accept OpenAPI")
		}
	default:
		return nil, errors.New("expected REST or Unstructured template")
	}
	if item.Mappings == nil {
		item.Mappings = []json.RawMessage{}
	}
	mappings := make([]wireMapping, len(item.Mappings))
	size := 0
	for i, raw := range item.Mappings {
		size += len(raw)
		if size > wireProjectLimit {
			return nil, errors.New("template mappings exceed 20 MiB")
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&mappings[i]) != nil {
			return nil, fmt.Errorf("invalid mapping %d", i+1)
		}
	}
	stubs, _, err := compileWireMappings(0, mappings)
	if err != nil {
		return nil, err
	}
	for _, stub := range stubs {
		if stub.RateLimitName != nil || stub.CSVBinding() != nil {
			return nil, errors.New("template cannot depend on project-specific rate limits or data sources")
		}
	}
	return stubs, nil
}

func planTemplates(ctx context.Context, current models.TemplateCatalogue, in models.TemplateSync) (models.TemplatePlan, []models.APITemplate, []string, error) {
	plan := models.TemplatePlan{Revision: current.Revision, Actions: []models.TemplateAction{}}
	remote := make(map[string]models.TemplateSummary, len(current.Templates))
	for _, item := range current.Templates {
		remote[item.Slug] = item
	}
	var changes []models.APITemplate
	var remove []string
	seen := map[string]bool{}
	for i, item := range in.Templates {
		if strings.HasPrefix(item.Slug, builtinPrefix) {
			return plan, nil, nil, errors.New("built-in templates are read-only")
		}
		if seen[item.Slug] {
			return plan, nil, nil, errors.New("duplicate template slug")
		}
		seen[item.Slug] = true
		if _, err := compileAPITemplate(ctx, &item); err != nil {
			return plan, nil, nil, fmt.Errorf("template %d: %w", i+1, err)
		}
		_, summary, err := item.Encode()
		if err != nil {
			return plan, nil, nil, err
		}
		action := "create"
		if old, ok := remote[item.Slug]; ok {
			action = "update"
			if old.Digest == summary.Digest {
				action = "unchanged"
			}
			delete(remote, item.Slug)
		}
		if action != "unchanged" {
			changes = append(changes, item)
		}
		plan.Actions = append(plan.Actions, models.TemplateAction{Slug: item.Slug, Name: item.Name, Action: action})
	}
	if !in.Prune && len(remote)+len(in.Templates) > 500 {
		return plan, nil, nil, errors.New("catalogue exceeds 500 templates")
	}
	for _, item := range remote {
		action := "keep"
		if in.Prune {
			action = "delete"
			remove = append(remove, item.Slug)
		}
		plan.Actions = append(plan.Actions, models.TemplateAction{Slug: item.Slug, Name: item.Name, Action: action})
	}
	sort.Slice(plan.Actions, func(i, j int) bool { return plan.Actions[i].Slug < plan.Actions[j].Slug })
	return plan, changes, remove, nil
}

func syncTemplates(w http.ResponseWriter, r *http.Request, store templateStore) {
	var in models.TemplateSync
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, models.TemplateSyncLimit))
	dec.DisallowUnknownFields()
	err := dec.Decode(&in)
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		http.Error(w, "template sync exceeds 64 MiB", 413)
		return
	}
	if err != nil || dec.Decode(new(any)) != io.EOF || in.Templates == nil || len(in.Templates) > 500 {
		http.Error(w, "expected an array of up to 500 templates", 400)
		return
	}
	if !in.DryRun && in.Revision == "" {
		http.Error(w, "preview the catalogue before publishing", 428)
		return
	}
	current, err := store.ListAPITemplates(r.Context())
	if err != nil {
		http.Error(w, "cannot read catalogue", 500)
		return
	}
	if !in.DryRun && current.Revision != in.Revision {
		http.Error(w, "catalogue changed; preview again", 412)
		return
	}
	plan, changes, remove, err := planTemplates(r.Context(), current, in)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if !in.DryRun {
		err = store.UpdateAPITemplates(r.Context(), in.Revision, changes, remove)
		if errors.Is(err, storage.ErrConflict) {
			http.Error(w, "catalogue changed; preview again", 412)
			return
		}
		if err != nil {
			http.Error(w, "could not publish catalogue", 500)
			return
		}
	}
	writeJSON(w, plan)
}

type templateRoute struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Status int    `json:"status"`
}

type apiTemplatePreview struct {
	models.TemplateSummary
	Logo   *models.TemplateLogo `json:"logo,omitempty"`
	Routes []templateRoute      `json:"routes"`
}

// Keep response bodies, credential matchers and full contracts out of the
// project picker. It only needs a short sample of the template's routes.
func previewAPITemplate(item models.APITemplate, summary models.TemplateSummary) (apiTemplatePreview, error) {
	preview := apiTemplatePreview{TemplateSummary: summary, Logo: item.Logo, Routes: []templateRoute{}}
	for _, raw := range item.Mappings[:min(8, len(item.Mappings))] {
		var m wireMapping
		if err := json.Unmarshal(raw, &m); err != nil || m.Request == nil || m.Response == nil {
			return preview, errors.New("missing request or response")
		}
		req := m.Request
		pattern := "*"
		for _, value := range []wireURL{req.Path, req.Template, req.URL, req.PathPattern, req.Pattern} {
			if value != "" {
				pattern = string(value)
				break
			}
		}
		if req.URL != "" {
			pattern, _, _ = strings.Cut(pattern, "?")
		}
		if len(pattern) > 256 {
			pattern = strings.ToValidUTF8(pattern[:256], "") + "…"
		}
		method := req.Method
		if method == "" {
			method = "ANY"
		}
		status := m.Response.Status
		if status == 0 && m.Response.Fault == "" {
			status = 200
		}
		preview.Routes = append(preview.Routes, templateRoute{Method: method, URL: pattern, Status: status})
	}
	return preview, nil
}
