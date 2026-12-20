package postgresql

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestJSONSchemaWireMockServerRunnerAndJournal(t *testing.T) {
	s := auditTestStorage(t, 105)
	ctx := audit.WithActor(context.Background(), "editor")
	enabled := true
	if _, err := s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordBodies: &enabled}); err != nil {
		t.Fatal(err)
	}
	api := rest.New(nil, s, s, s, s)
	call := func(handler http.HandlerFunc, method, path, body string, want int) string {
		t.Helper()
		r := mux.SetURLVars(httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatal(method, path, w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	const pattern = `{"matchesJsonSchema":{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"tag":{"type":"string"}}},"schemaVersion":"V202012"}`
	const mappings = `{"mappings":[
        {"name":"fallback","request":{"method":"POST","urlPath":"/schema-match"},"response":{"status":400,"body":"invalid"}},
        {"name":"matched","metadata":{"name":"schema"},"request":{"method":"POST","urlPath":"/schema-match","bodyPatterns":[` + pattern + `]},"response":{"status":201,"body":"ok"}}
    ]}`
	call(api.ImportWireMock, "POST", "/", strings.Replace(mappings, "V202012", "V3", 1), 400)
	if rows, err := s.Stubs(ctx, "1"); err != nil || len(rows) != 0 {
		t.Fatal("invalid batch saved", rows, err)
	}
	call(api.ImportWireMock, "POST", "/", mappings, 200)
	exported := call(api.ExportWireMock, "GET", "/", "", 200)
	if !strings.Contains(exported, `"schemaVersion":"V202012"`) {
		t.Fatal(exported)
	}
	local, err := rest.NewPlayback([]byte(exported))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"name":"Ada"}`, 201}, {`{"name":"Bob","tag":3}`, 400}, {`{}`, 400}, {"not JSON", 400},
	} {
		call(api.ServeStub, "POST", "/projects/1/schema-match", tc.body, tc.status)
		call(local.ServeHTTP, "POST", "/schema-match", tc.body, tc.status)
	}
	if count := call(api.GetRestRequestLogs, "POST", "/?view=count", `{"bodyPatterns":[`+pattern+`]}`, 200); count != `{"count":1}` {
		t.Fatal(count)
	}
	if found := call(api.FindMappingsByMetadata, "POST", "/", pattern, 200); !strings.Contains(found, `"total":1`) {
		t.Fatal(found)
	}
}
