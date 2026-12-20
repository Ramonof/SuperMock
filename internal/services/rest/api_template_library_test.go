package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestBuiltinTemplateLibrary(t *testing.T) {
	lib, err := builtinTemplates()
	if err != nil || len(lib.items) == 0 || len(lib.items) != len(lib.summaries) {
		t.Fatal(err, len(lib.items))
	}
	ctx := context.Background()
	for _, summary := range lib.summaries {
		t.Run(summary.Slug, func(t *testing.T) {
			item, err := lookupAPITemplate(ctx, nil, summary.Slug)
			if err != nil || summary.Count == 0 || len(summary.Tags) == 0 || summary.Description == "" {
				t.Fatal(summary, err)
			}
			again, err := templateFromSpec(item.Slug, item.OpenAPI)
			if err != nil {
				t.Fatal(err)
			}
			_, version, err := again.Encode()
			if err != nil || version.Digest != summary.Digest {
				t.Fatal("unstable digest", err)
			}
			stubs, err := compileAPITemplate(ctx, &item)
			if err != nil || len(stubs) != summary.Count {
				t.Fatal(err, len(stubs))
			}
			if _, _, _, err := planTemplates(ctx, models.TemplateCatalogue{}, models.TemplateSync{Templates: []models.APITemplate{item}}); err == nil {
				t.Fatal("sync allowed a reserved identifier")
			}
			preview, err := previewAPITemplate(item, summary)
			if err != nil || len(preview.Routes) != min(8, len(stubs)) {
				t.Fatal(err)
			}
			for _, s := range stubs {
				if s.Type == "proxy" || len(s.Webhooks()) > 0 {
					t.Fatalf("non-local mapping %s", s.Name)
				}
				if s.Type == "json" && (!json.Valid([]byte(s.ResponseBody)) || s.ResponseBody == "{}") {
					t.Fatalf("expected JSON for %s", s.Name)
				}
			}
		})
	}
}

type libraryRequest struct {
	method, path string
	status       int
	contains     string
}

func checkLibraryRoutes(t *testing.T, slug string, cases []libraryRequest) {
	t.Helper()
	item, err := lookupAPITemplate(context.Background(), nil, models.BuiltinTemplatePrefix+slug)
	if err != nil {
		t.Fatal(err)
	}
	stubs, err := compileAPITemplate(context.Background(), &item)
	if err != nil || len(stubs) != len(cases) {
		t.Fatalf("got %d routes: %v", len(stubs), err)
	}
	for i := range stubs {
		stubs[i].ProjectId = 1
		stubs[i].ID = i + 1
	}
	service := newTestService(&testStore{stubs: stubs})
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, "/projects/1"+tc.path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != tc.status || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), tc.contains) || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s %s got %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestBuiltinJiraCloud(t *testing.T) {
	checkLibraryRoutes(t, "jira-cloud", []libraryRequest{
		{"GET", "/rest/api/3/myself", 200, "Alex Morgan"},
		{"POST", "/rest/api/3/issue", 201, "DEMO-1"},
		{"GET", "/rest/api/3/issue/DEMO-1?fields=status", 200, "In Progress"},
	})
}

func TestBuiltinResend(t *testing.T) {
	checkLibraryRoutes(t, "resend", []libraryRequest{
		{"POST", "/emails", 200, "c95242bf-d9e6-4de1-924d-eaecbc6026da"},
		{"GET", "/emails/c95242bf-d9e6-4de1-924d-eaecbc6026da", 200, "delivered"},
		{"GET", "/emails?limit=10", 200, "Your order is ready"},
	})
}

func TestBuiltinElevenlabs(t *testing.T) {
	checkLibraryRoutes(t, "elevenlabs", []libraryRequest{
		{"GET", "/v2/voices?search=Taylor", 200, "Taylor"},
		{"GET", "/v1/voices/demoVoice0abcdefghij", 200, "narration"},
		{"GET", "/v1/models", 200, "eleven_multilingual_v2"},
	})
}

func TestBuiltinTavily(t *testing.T) {
	checkLibraryRoutes(t, "tavily", []libraryRequest{
		{"POST", "/search", 200, "Offline mode"},
		{"POST", "/extract", 200, "download your workspace"},
		{"POST", "/map", 200, "/settings"},
	})
}

func TestBuiltinPerplexity(t *testing.T) {
	checkLibraryRoutes(t, "perplexity", []libraryRequest{
		{"POST", "/chat/completions", 200, "chat.completion"},
		{"POST", "/search", 200, "Offline mode"},
	})
}

func TestBuiltinDiscord(t *testing.T) {
	checkLibraryRoutes(t, "discord", []libraryRequest{
		{"GET", "/api/v10/users/@me", 200, "demo_bot"},
		{"GET", "/api/v10/channels/1453632921600000003/messages?limit=5", 200, "Deployment finished"},
		{"GET", "/api/v10/channels/1453632921600000003/messages/1453632921600000002", 200, "1453632921600000002"},
		{"POST", "/api/v10/channels/1453632921600000003/messages", 200, "Deployment finished"},
	})
}

func TestBuiltinSnowflake(t *testing.T) {
	checkLibraryRoutes(t, "snowflake", []libraryRequest{
		{"POST", "/api/v2/statements", 200, "TOTAL"},
		{"GET", "/api/v2/statements/01b70111-0000-1000-0000-000000001234?partition=0", 200, "jsonv2"},
		{"POST", "/api/v2/statements/01b70111-0000-1000-0000-000000001234/cancel", 200, "canceled"},
	})
}

func TestBuiltinHuggingFace(t *testing.T) {
	checkLibraryRoutes(t, "hugging-face", []libraryRequest{
		{"GET", "/api/models?search=ticket", 200, "ticket-classifier"},
		{"GET", "/api/models/demo/ticket-classifier", 200, "config.json"},
		{"GET", "/api/datasets?limit=1", 200, "support-tickets"},
		{"GET", "/api/datasets/demo/support-tickets", 200, "train.json"},
	})
}

func TestBuiltinWhatsappBusiness(t *testing.T) {
	checkLibraryRoutes(t, "whatsapp-business", []libraryRequest{
		{"GET", "/v23.0/111222333/phone_numbers", 200, "Demo Shop"},
		{"GET", "/v23.0/101010000001234/whatsapp_business_profile?fields=about", 200, "Order updates"},
		{"POST", "/v23.0/101010000001234/messages", 200, "wamid."},
	})
}

func libraryPlayback(t *testing.T, item models.APITemplate) http.Handler {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"mappings": item.Mappings})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewPlayback(raw)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestLibraryExplicitStateMappings(t *testing.T) {
	const spec = `openapi: 3.0.3
info: {title: Notes, version: '1'}
paths:
  /note:
    post:
      responses:
        '200': {description: Saved}
    get:
      responses:
        '200': {description: Current value}
x-supermock-mappings:
  - name: Save
    request: {method: POST, urlPath: /note}
    response: {body: saved}
    serveEventListeners:
      - name: change-state
        parameters:
          operations:
            - {operation: SET, context: notes, key: current, value: "{{request.body}}"}
  - name: Read
    request: {method: GET, urlPath: /note}
    response:
      body: "{{{state 'current' context='notes'}}}"
      transformers: [response-template]
`
	item, err := templateFromSpec("builtin.notes", spec)
	if err != nil || len(item.Mappings) != 2 {
		t.Fatal(err)
	}
	a, b := libraryPlayback(t, item), libraryPlayback(t, item)
	for _, tc := range []struct {
		handler      http.Handler
		method, want string
	}{{a, "POST", "saved"}, {a, "GET", "<value>"}, {b, "GET", ""}} {
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, httptest.NewRequest(tc.method, "/note", strings.NewReader("<value>")))
		if w.Code != 200 || w.Body.String() != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, bad := range []string{"null", "{}", "[]", "[{}]", `[{"request":{"urlPath":"/note"},"response":{"proxyBaseUrl":"https://example.org"}}]`} {
		prefix, _, _ := strings.Cut(spec, "x-supermock-mappings:")
		if _, err := templateFromSpec("builtin.notes", prefix+"x-supermock-mappings: "+bad); err == nil {
			t.Error(bad)
		}
	}
}
