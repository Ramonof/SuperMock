package postgresql

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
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
