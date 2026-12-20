package postgresql

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestWireFileTemplateStorageAndRestore(t *testing.T) {
	s := auditTestStorage(t, 111)
	ctx := audit.WithActor(context.Background(), "editor")
	api := rest.New(nil, s, s, s, s)
	call := func(handler http.HandlerFunc, method, path, body string) string {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	version := func() int64 {
		t.Helper()
		rows, err := s.ProjectVersions(ctx, 1, 0, 1)
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		return rows[0].ID
	}
	data := base64.StdEncoding.EncodeToString([]byte("hello {{request.query.who}}"))
	call(api.ImportWireMock, "POST", "/", `{"request":{"method":"GET","urlPath":"/demo"},"response":{"bodyFileName":"en/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockBodyFiles":{"en/GET.txt":"`+data+`"}}}}`)
	first := version()
	check := func() {
		t.Helper()
		if got := call(api.ServeStub, "GET", "/projects/1/demo?who=Joe", ""); got != "hello Joe" {
			t.Fatal(got)
		}
		snapshot := call(api.ExportWireMock, "GET", "/", "")
		local, err := rest.NewPlayback([]byte(snapshot))
		if err != nil {
			t.Fatal(err)
		}
		if got := call(local.ServeHTTP, "GET", "/demo?who=Kim", ""); got != "hello Kim" {
			t.Fatal(got)
		}
	}
	check()
	if _, err := s.db.Exec("UPDATE reststubs SET type='text',response_body='changed' WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	if got := call(api.ServeStub, "GET", "/projects/1/demo", ""); got != "changed" {
		t.Fatal(got)
	}
	if _, err := s.RestoreVersionAsset(ctx, 1, first, models.VersionRestore{Head: version(), Asset: "rest_stub", Key: "1", Side: "after"}); err != nil {
		t.Fatal(err)
	}
	check()
}
