package postgresql

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestServerProxyPersistsAndLogsUpstreamStatus(t *testing.T) {
	store := auditTestStorage(t, 104)
	ctx := audit.WithActor(context.Background(), "editor")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/base/ping?q=1" || r.Header.Get("X-Mode") != "from-db" {
			t.Errorf("upstream request %s %v", r.RequestURI, r.Header)
		}
		w.WriteHeader(202)
		io.WriteString(w, "ok")
	}))
	defer up.Close()
	t.Setenv("SUPERMOCK_PROXY_ORIGINS", fmt.Sprintf(`{"1":[%q]}`, up.URL))
	api := func() *rest.Rest { return rest.New(slog.Default(), store, store, store, store) }
	cfg := fmt.Sprintf(`{"proxyBaseUrl":"%s/base","additionalProxyRequestHeaders":{"X-Mode":"from-db"}}`, up.URL)
	body, err := json.Marshal(models.RestStub{Name: "gateway", Path: "/ping", Method: "GET", Type: "proxy", ResponseBody: cfg, ResponseHeaders: "{}", ResponseStatus: 200, ResponseSequence: "[]", QueryParams: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/stub", strings.NewReader(string(body))).WithContext(ctx)
	api().CreateRestStub(w, mux.SetURLVars(req, map[string]string{"project_id": "1"}))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	rows, err := store.Stubs(ctx, "1")
	if err != nil || len(rows) != 1 || rows[0].Type != "proxy" || rows[0].ResponseBody != cfg {
		t.Fatal(err, rows)
	}
	w = httptest.NewRecorder()
	api().ServeStub(w, httptest.NewRequest("GET", "/projects/1/ping?q=1", nil))
	if w.Code != 202 || w.Body.String() != "ok" {
		t.Fatal(w.Code, w.Body.String())
	}
	var status int
	if err := store.db.Get(&status, "SELECT status FROM rest_request_logs WHERE project_id=1 AND matched AND stub_id=$1", rows[0].ID); err != nil || status != 202 {
		t.Fatal(err, status)
	}
}
