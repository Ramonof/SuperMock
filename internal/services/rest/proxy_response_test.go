package rest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestServerProxyGrantValidation(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{"1":null}`, `{"01":["https://example.org"]}`, `{"0":[]}`, `{"1":["https://example.org"],"2":["http://user:pw@localhost"]}`, `{"2":["http://example.org/path"]}`} {
		if grants, err := parseProjectProxyOrigins(raw); err == nil || grants != nil {
			t.Fatal(raw, grants, err)
		}
	}
	t.Setenv("SUPERMOCK_PROXY_ORIGINS", `{"7":["https://api.example.org"]}`)
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", "https://other.example.org")
	s := newTestService(&testStore{})
	stub := models.RestStub{ProjectId: 7, Type: "proxy", Name: "a", Method: "GET", Path: "/a", ResponseBody: `{"proxyBaseUrl":"https://api.example.org/base"}`}
	if err := s.validateStoredStub(stub); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"proxyBaseUrl":"https://other.example.org"}`, `{}`, `{"proxyBaseUrl":"https://api.example.org","typo":"x"}`, `{"proxyBaseUrl":"https://api.example.org","templated":"true"}`, stub.ResponseBody + `{}`} {
		bad := stub
		bad.ResponseBody = raw
		if err := s.validateStoredStub(bad); err == nil {
			t.Fatal(raw)
		}
	}
	stub.ResponseSequence = `[{"response_body":"{\"proxyBaseUrl\":\"https://other.example.org\"}"}]`
	if err := s.validateStoredStub(stub); err == nil {
		t.Fatal("allowed an unapproved sequence step")
	}
	stub.ResponseSequence = ""
	stub.ProjectId = 8
	if err := s.validateStoredStub(stub); err == nil {
		t.Fatal("grant leaked into another project")
	}
}

func TestServerProxyCRUDAndJournal(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "blue" || r.Method != "POST" || r.RequestURI != "/v2/item?sku=a%2Fb" || r.Header.Get("X-Label") != "blue" || r.Header.Get("X-Keep") != "allowed" || r.Header.Get("X-Remove") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Forwarded-Host") != "" {
			t.Errorf("unexpected upstream request %s %s %v %q %v", r.Method, r.RequestURI, r.Header, body, err)
		}
		w.Header().Set("Location", "http://"+r.Host+"/next")
		w.Header().Add("X-Multi", "one")
		w.Header().Add("X-Multi", "two")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(207)
		io.WriteString(w, `{"self":"http://`+r.Host+`/item"}`)
	}))
	defer up.Close()
	t.Setenv("SUPERMOCK_PROXY_ORIGINS", fmt.Sprintf(`{"7":[%q]}`, up.URL))
	store := &testStore{}
	s := newTestService(store)
	api := mux.NewRouter()
	api.HandleFunc("/p/{project_id}", s.CreateRestStub).Methods("POST")
	api.HandleFunc("/p/{project_id}/{id}", s.UpdateRestStub).Methods("PUT")
	api.HandleFunc("/p/{project_id}/{id}", s.GetRestStubById).Methods("GET")
	cfg := fmt.Sprintf(`{"proxyBaseUrl":%q,"proxyUrlPrefixToRemove":"/api","templated":true,"additionalProxyRequestHeaders":{"X-Label":"{{val1}}"},"removeProxyRequestHeaders":["X-Remove"],"rewriteOriginHostname":true}`, up.URL+"/v2")
	stub := models.RestStub{Name: "forward", Method: "POST", Path: "/api/item", Type: "proxy", ResponseBody: cfg, ResponseHeaders: `{"X-Reply":"{{val1}}"}`}
	if err := json.Unmarshal([]byte(`{"stateOperations":[{"operation":"SET_VARIABLE","key":"val1","value":"{{request.body}}"}]}`), &stub.RequestConditions); err != nil {
		t.Fatal(err)
	}
	send := func(method, path string, want int) models.RestStub {
		t.Helper()
		raw, err := json.Marshal(stub)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(string(raw))))
		if w.Code != want {
			t.Fatal(method, path, w.Code, w.Body.String())
		}
		var result models.RestStub
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Body.String())
		}
		return result
	}
	send("POST", "/p/8", 400)
	send("PUT", "/p/8/1", 400)
	saved := send("POST", "/p/7", 200)
	if len(store.saved) != 1 || saved.ResponseBody != cfg || saved.ProjectId != 7 || saved.Type != "proxy" {
		t.Fatal(saved, store.saved)
	}
	store.stubs = []models.RestStub{saved}
	if got := send("GET", "/p/7/1", 200); got.ResponseBody != cfg {
		t.Fatal(got)
	}
	stub.Name = "updated"
	if got := send("PUT", "/p/7/1", 200); got.ID != 1 || got.Name != "updated" || got.ResponseBody != cfg {
		t.Fatal(got)
	}
	front := httptest.NewServer(http.HandlerFunc(s.ServeStub))
	defer front.Close()
	req, err := http.NewRequest("POST", front.URL+"/projects/7/api/item?sku=a%2Fb", strings.NewReader("blue"))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "caller.invalid"
	for _, key := range []string{"Authorization", "Cookie", "X-Forwarded-Host", "X-Remove"} {
		req.Header.Set(key, "private")
	}
	req.Header.Set("X-Keep", "allowed")
	res, err := front.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 207 || res.Header.Get("X-Reply") != "blue" || len(res.Header.Values("X-Multi")) != 2 || res.Header.Get("Location") != front.URL+"/projects/7/next" || string(body) != `{"self":"`+front.URL+`/projects/7/item"}` {
		t.Fatal(res.StatusCode, res.Header, string(body), err)
	}
	front.Close()
	if hits.Load() != 1 || len(store.logs) != 1 || store.logs[0].Status != 207 || !store.logs[0].Matched || store.logs[0].StubID == nil || *store.logs[0].StubID != 1 {
		t.Fatal(store.logs)
	}
	t.Setenv("SUPERMOCK_PROXY_ORIGINS", "")
	disabled := newTestService(store)
	w := httptest.NewRecorder()
	disabled.ServeStub(w, httptest.NewRequest("POST", "/projects/7/api/item", nil))
	if w.Code != 403 || hits.Load() != 1 || store.logs[1].Status != 403 {
		t.Fatal(w.Code, store.logs)
	}
}

func TestServerProxyWireRoundTripAndPermissions(t *testing.T) {
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer other.Close()
	t.Setenv("SUPERMOCK_PROXY_ORIGINS", `{"7":["https://approved.example"]}`)
	store := &versionedWireStore{}
	s := New(nil, store, store, store, store)
	bundle := `{"mappings":[{"name":"fallback","request":{"method":"GET","urlPath":"/item"},"response":{"proxyBaseUrl":"http://{{request.query.peer}}/v1","proxyUrlPrefixToRemove":"/item","additionalProxyRequestHeaders":{"X-A":"v"},"removeProxyRequestHeaders":["X-B"],"transformers":["response-template"]},"metadata":{"supermockRewriteOriginHostname":true}}]}`
	call := func(fn http.HandlerFunc, method, project, raw, tag string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest(method, "/", strings.NewReader(raw)), map[string]string{"project_id": project})
		if tag != "" {
			req.Header.Set("If-Match", tag)
		}
		w := httptest.NewRecorder()
		fn(w, req)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w
	}
	call(s.ImportWireMock, "POST", "8", bundle, "", 400)
	if store.batchCalls != 0 {
		t.Fatal("unauthorized import persisted")
	}
	call(s.ImportWireMock, "POST", "7", bundle, "", 200)
	store.stubs = store.saved
	export := call(s.ExportWireMock, "GET", "7", "", "", 200)
	tag := export.Header().Get("ETag")
	restored := export.Body.String()
	for _, key := range []string{"proxyBaseUrl", "proxyUrlPrefixToRemove", "additionalProxyRequestHeaders", "removeProxyRequestHeaders", "response-template", "supermockRewriteOriginHostname"} {
		if !strings.Contains(restored, key) {
			t.Fatal(key, restored)
		}
	}
	if strings.Contains(restored, "Content-Type") || strings.Contains(restored, `"body":`) {
		t.Fatal(restored)
	}
	call(s.ReplaceWireMock, "PUT", "7", strings.Replace(restored, "http://{{request.query.peer}}", other.URL, 1), tag, 400)
	if store.writes != 0 {
		t.Fatal("replaced with denied target")
	}
	call(s.ReplaceWireMock, "PUT", "7", restored, tag, 204)
	if store.writes != 1 || store.stubs[0].Type != "proxy" || store.stubs[0].ResponseBody != store.saved[0].ResponseBody {
		t.Fatal(store.stubs)
	}
	w := httptest.NewRecorder()
	s.ServeStub(w, httptest.NewRequest("GET", "/projects/7/item?peer="+strings.TrimPrefix(other.URL, "http://"), nil))
	if w.Code != 403 || calls.Load() != 0 {
		t.Fatal(w.Code, calls.Load())
	}
}

func TestServerProxySequenceNeverReturnsConfiguration(t *testing.T) {
	base := models.RestStub{Type: "proxy", ResponseBody: `{"proxyBaseUrl":"https://example.org","additionalProxyRequestHeaders":{"X-Key":"private"}}`}
	if got := (models.ResponseStep{Type: "text"}).Apply(base); got.ResponseBody != "" {
		t.Fatal("proxy configuration exposed as text")
	}
	body := "fallback"
	if got := (models.ResponseStep{Type: "text", Body: &body}).Apply(base); got.ResponseBody != body {
		t.Fatal(got)
	}
	if got := (models.ResponseStep{}).Apply(base); got.ResponseBody != base.ResponseBody {
		t.Fatal("lost inherited proxy")
	}
}

func TestProxyHostnameTransformer(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		invalid bool
	}{
		{`{"response":{"proxyBaseUrl":"https://api.example","transformers":["proxied-hostname-rewrite"]}}`, false},
		{`{"response":{"proxyBaseUrl":"https://api.example"},"metadata":{"supermockRewriteOriginHostname":true}}`, false},
		{`{"response":{"body":"ok","transformers":["proxied-hostname-rewrite"]}}`, true},
		{`{"response":{"proxyBaseUrl":"https://api.example","transformers":["proxied-hostname-rewrite","proxied-hostname-rewrite"]}}`, true},
		{`{"response":{"proxyBaseUrl":"https://api.example","transformers":["proxied-hostname-rewrite"]},"metadata":{"supermockRewriteOriginHostname":false}}`, true},
	} {
		var m wireMapping
		if err := json.Unmarshal([]byte(tc.raw), &m); err != nil {
			t.Fatal(err)
		}
		m.Request = &wireRequest{Method: "GET", Path: "/links"}
		m.Name = "links"
		stub, err := m.stub(7)
		if tc.invalid {
			if err == nil {
				t.Errorf("accepted %s", tc.raw)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := parseProxyResponse(stub.ResponseBody)
		if err != nil || !cfg.Rewrite {
			t.Fatalf("missing rewrite: %+v, %v", cfg, err)
		}
		out, err := mappingFromStub(stub)
		if err != nil || len(out.Response.Transformers) != 1 || out.Response.Transformers[0] != "proxied-hostname-rewrite" || !strings.Contains(string(out.Metadata), "supermockRewriteOriginHostname") {
			t.Fatalf("export: %+v, %v", out, err)
		}
		again, err := out.stub(7)
		if err != nil || again.ResponseBody != stub.ResponseBody {
			t.Fatal(again.ResponseBody, err)
		}
	}
}
