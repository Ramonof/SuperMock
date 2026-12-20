package postgresql

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

func TestJournalDatabaseSourceSnapshot(t *testing.T) {
	s := auditTestStorage(t, 104)
	c, schema := externalPostgresFixture(t, s)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TABLE inventory(sku text, qty numeric, note text);
		INSERT INTO inventory VALUES ('tea',12,NULL),('milk',2,NULL),('bread',15,'');
		INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_fields)
		SELECT 1,'GET','/items/' || sku,200,true,jsonb_build_object('url','/items/' || sku) FROM inventory;`); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDatabaseSource(ctx, 1, dbsource.Table{Name: "stock", ConnectionID: c.ID, Schema: schema, Relation: "inventory"}, ""); err != nil {
		t.Fatal(err)
	}
	utils.ConfigureAuth("operator", "test-password", "test-secret-with-at-least-32-bytes")
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	utils.Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"operator","pwd":"test-password"}`)))
	var auth utils.AuthResponse
	if json.Unmarshal(login.Body.Bytes(), &auth) != nil || auth.AccessToken == "" {
		t.Fatal(login.Code)
	}
	api := rest.New(nil, s, s, s, s)
	const criteria = `{"urlPathTemplate":"/items/{sku}","customMatcher":{"name":"data-exists","parameters":{"id":"database:stock","query":"sku = '{{request.path.sku}}' AND qty > 9 AND note IS NULL"}}}`
	call := func(path, body string, status int) string {
		t.Helper()
		h := api.GetRestRequestLogs
		if path == "/remove" {
			h = api.DeleteFilteredRestRequests
		}
		req := mux.SetURLVars(httptest.NewRequest("POST", path, strings.NewReader(body)), map[string]string{"project_id": "1"})
		req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
		w := httptest.NewRecorder()
		utils.AuthMiddleware(http.HandlerFunc(h)).ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	var rows []models.RestRequestLog
	if raw := call("/", criteria, 200); json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 || rows[0].Path != "/items/tea" {
		t.Fatal(raw)
	}
	if raw := call("/?view=count", criteria, 200); raw != `{"count":1}` {
		t.Fatal(raw)
	}
	call("/remove", strings.Replace(criteria, "database:stock", "database:missing", 1), 400)
	if _, err := s.db.Exec(`INSERT INTO inventory SELECT 'extra', 50, NULL FROM generate_series(1,10001)`); err != nil {
		t.Fatal(err)
	}
	call("/remove", criteria, 400)
	if n, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{}); err != nil || n != 3 {
		t.Fatal("unexpected deletion", n, err)
	}
	if _, err := s.db.Exec(`DELETE FROM inventory WHERE sku='extra'; UPDATE inventory SET qty=20 WHERE sku='milk'`); err != nil {
		t.Fatal(err)
	}
	if raw := call("/remove", criteria, 200); raw != `{"deleted":2}` {
		t.Fatal(raw)
	}
	if all, err := s.FindRestRequests(ctx, "1", models.RequestLogFilter{}, 10); err != nil || len(all) != 1 || all[0].Path != "/items/bread" {
		t.Fatal(all, err)
	}
}
