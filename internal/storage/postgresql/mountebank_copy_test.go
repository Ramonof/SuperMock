package postgresql

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestMountebankCopyPersistsAcrossRequests(t *testing.T) {
	store := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "editor")
	api := func() *rest.Rest { return rest.New(slog.Default(), store, store, store, store) }
	document := `{"protocol":"http","stubs":[{"responses":[
        {"is":{"statusCode":"CODE","headers":{"X-Ref":"ITEM"},"body":"id=ITEM"},"repeat":2,"behaviors":[
            {"copy":{"from":"path","into":"CODE","using":{"method":"regex","selector":"[0-9]+"}}},
            {"copy":{"from":"body","into":"ITEM","using":{"method":"jsonpath","selector":"$.id"}}}
        ]},
        {"is":{"statusCode":202,"body":"static ITEM"}}
    ]}]}`
	req := httptest.NewRequest("POST", "/mountebank", strings.NewReader(document)).WithContext(ctx)
	out := httptest.NewRecorder()
	api().ImportMountebank(out, mux.SetURLVars(req, map[string]string{"project_id": "1"}))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	rows, err := store.Stubs(ctx, "1")
	if err != nil || len(rows) != 1 || rows[0].Type != "mountebank" {
		t.Fatal(rows, err)
	}
	for i, tc := range []struct {
		id, path, body, ref string
		status              int
	}{
		{"alpha", "/201", "id=alpha", "alpha", 201},
		{"beta", "/203", "id=beta", "beta", 203},
		{"gamma", "/299", "static ITEM", "", 202},
		{"delta", "/207", "id=delta", "delta", 207},
	} {
		req := httptest.NewRequest("POST", "/projects/1"+tc.path, strings.NewReader(`{"id":"`+tc.id+`"}`))
		out := httptest.NewRecorder()
		api().ServeStub(out, req)
		if out.Code != tc.status || out.Body.String() != tc.body || out.Header().Get("X-Ref") != tc.ref {
			t.Fatalf("step %d: %d %q %v", i, out.Code, out.Body.String(), out.Header())
		}
	}
	after, err := store.Stubs(ctx, "1")
	if err != nil || len(after) != 1 || rows[0].ResponseBody != after[0].ResponseBody || rows[0].ResponseSequence != after[0].ResponseSequence {
		t.Fatal("playback changed stored rules", after, err)
	}
}

func TestMountebankLookupUsesCurrentProjectCSV(t *testing.T) {
	store := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "editor")
	if _, err := store.db.Exec("INSERT INTO projects(name) VALUES ('other')"); err != nil {
		t.Fatal(err)
	}
	save := func(project int, data string, replace bool) {
		t.Helper()
		info, err := store.SaveCSVSource(ctx, project, "stock.csv", models.CSVSourceChange{Contents: &data}, replace)
		if err != nil || info == nil {
			t.Fatal(info, err)
		}
	}
	save(2, "id,Name\n01,private", false)
	api := func() *rest.Rest { return rest.New(slog.Default(), store, store, store, store) }
	document := `{"protocol":"http","stubs":[{"responses":[
 {"is":{"body":"ITEM['Name']"},"behaviors":[{"lookup":{"key":{"from":{"query":"id"},"using":{"method":"regex","selector":".+"}},"fromDataSource":{"csv":{"path":"stock.csv","keyColumn":"id"}},"into":"ITEM"}}]},
 {"is":{"body":"static"}}]}]}`
	req := httptest.NewRequest("POST", "/mountebank", strings.NewReader(document)).WithContext(ctx)
	w := httptest.NewRecorder()
	api().ImportMountebank(w, mux.SetURLVars(req, map[string]string{"project_id": "1"}))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	check := func(want string) {
		t.Helper()
		out := httptest.NewRecorder()
		api().ServeStub(out, httptest.NewRequest("GET", "/projects/1/item?id=01", nil))
		if out.Code != 200 || out.Body.String() != want {
			t.Fatalf("got %d %q want %q", out.Code, out.Body.String(), want)
		}
	}
	check("ITEM['Name']")
	save(1, "id,Name\n01,Apple", false)
	check("static")
	check("Apple")
	save(1, "id,Name\n01,Pear", true)
	check("static")
	check("Pear")
}
