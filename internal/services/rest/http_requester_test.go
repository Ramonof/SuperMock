package rest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func callHTTPTester(t *testing.T, s *Rest, data string, want int) httpTestResult {
	t.Helper()
	r := httptest.NewRequest("POST", "http://mock.test/api/v1/mock-apis/7/request", strings.NewReader(data))
	r = mux.SetURLVars(r, map[string]string{"project_id": "7"})
	r.Header.Set("Authorization", "Basic dTpw")
	r.Header.Set("Cookie", "session=secret")
	r.Header.Set("X-Private", "private")
	w := httptest.NewRecorder()
	s.testHTTPRequest(w, r)
	if w.Code != want || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Location") != "" {
		t.Fatalf("management response %v %v: %.160s", w.Code, w.Header(), w.Body.String())
	}
	var result httpTestResult
	if want == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestHTTPTesterServesMockAndRecordsOneRequest(t *testing.T) {
	store := &testStore{stubs: []models.RestStub{{ID: 3, ProjectId: 7, Method: "POST", Path: "/price", Type: "template", QueryParams: "{}", ResponseStatus: 307,
		ResponseHeaders: `{"Set-Cookie":["a=1","b=2"],"Location":"https://example.org/next"}`,
		ResponseBody:    `{{request.method}}|{{{request.url}}}|{{request.headers.X-Value.[1]}}|{{{request.body}}}|{{request.headers.Authorization}}|{{request.cookies.session}}|{{request.headers.X-Private}}`}}}
	s := newTestService(store)
	got := callHTTPTester(t, s, `{"method":"POST","path":"/price?sku=A%2FB&item=10","headers":{"x-value":["one","two"],"Content-Type":"text/plain"},"body":"request"}`, 200)
	if got.Status != 307 || got.Headers.Get("Location") != "https://example.org/next" || !slices.Equal(got.Headers.Values("Set-Cookie"), []string{"a=1", "b=2"}) || got.Body != "POST|/price?sku=A%2FB&item=10|two|request|||" {
		t.Fatalf("%+v", got)
	}
	if len(store.logs) != 1 || store.logs[0].ProjectID != 7 || store.logs[0].Path != "/price" || store.logs[0].Status != 307 {
		t.Fatal(store.logs)
	}
	if got := callHTTPTester(t, s, `{"method":"GET","path":"/missing"}`, 200); got.Status != 404 {
		t.Fatal(got)
	}
}

func TestHTTPTesterSeparatesMockCredentials(t *testing.T) {
	auth, ok := (mockAuthInput{Kind: "basic", Username: "u", Password: "p"}).basicSettings()
	if !ok {
		t.Fatal("basic auth configuration")
	}
	store := &mockAuthTestStore{auth: auth, testStore: &testStore{stubs: []models.RestStub{{ID: 1, ProjectId: 7, Method: "GET", Path: "/auth", Type: "template", ResponseBody: "ok:{{request.headers.Authorization}}"}}}}
	s := New(nil, store, store, store, store)
	if got := callHTTPTester(t, s, `{"method":"GET","path":"/auth"}`, 200); got.Status != 401 || len(store.logs) != 0 {
		t.Fatal(got, store.logs)
	}
	got := callHTTPTester(t, s, `{"method":"GET","path":"/auth","headers":{"Authorization":"Basic dTpw"}}`, 200)
	if got.Status != 200 || got.Body != "ok:" || len(store.logs) != 1 {
		t.Fatal(got, store.logs)
	}
}

func TestHTTPTesterRejectsInvalidInputs(t *testing.T) {
	store := &testStore{}
	s := newTestService(store)
	for _, data := range []string{
		`{"method":"GET","path":"https://example.org/x"}`, `{"method":"GET","path":"//other/x"}`,
		`{"method":"GET","path":"/a#hash"}`, `{"method":"GET","path":"/%zz"}`,
		`{"method":"GET","path":"/a%0A"}`, `{"method":"CONNECT","path":"/"}`, `{"method":"GET","path":"/","project":2}`,
		`{"method":"POST","path":"/","body":"abc","base64Body":"YQ=="}`, `{"method":"POST","path":"/","base64Body":"!"}`,
		`{"method":"GET","path":"/","headers":{"Host":"evil.test"}}`, `{"method":"GET","path":"/","headers":{"Content-Length":"12"}}`,
		`{"method":"GET","path":"/","headers":{"x":"1","X":"2"}}`, `{"method":"GET","path":"/","headers":{"x":"a\nb"}}`,
		`{"method":"GET","path":"/","path":"/ignored"}`, `{"method":"GET","path":"/"}{}`,
		`{"method":"POST","path":"/","body":"` + strings.Repeat("x", requesterBodyLimit+1) + `"}`,
	} {
		callHTTPTester(t, s, data, 400)
	}
	callHTTPTester(t, s, strings.Repeat("x", 2<<20+1), 413)
	if len(store.logs) > 0 {
		t.Fatal(store.logs)
	}
	route := mux.NewRouter()
	s.RegisterWireSettings(route, nil)
	out := httptest.NewRecorder()
	route.ServeHTTP(out, httptest.NewRequest("POST", "/mock-apis/7/request", nil))
	if out.Code != 401 {
		t.Fatal(out.Code)
	}
}

func TestHTTPTesterBodyLimitAndFaults(t *testing.T) {
	data := []byte{0, 1, 0xfe, 0xff}
	encoded := base64.StdEncoding.EncodeToString(data)
	req, err := (httpTestInput{Method: "POST", Path: "/bytes%2Fhere?q=1", Base64Body: &encoded}).request(context.Background(), 7, httptest.NewRequest("POST", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	if req.RequestURI != "/projects/7/bytes%2Fhere?q=1" || req.ContentLength != 4 {
		t.Fatal(req)
	}
	got := runMockRequest(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(103)
		w.WriteHeader(201)
		_, _ = w.Write(data)
	}, req)
	if got.Status != 201 || got.Body != "" || got.Base64Body != encoded {
		t.Fatal(got)
	}
	got = runMockRequest(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("first"))
		_, _ = w.Write([]byte(strings.Repeat("x", requesterBodyLimit)))
	}, req)
	if !got.Truncated || len(got.Body) != requesterBodyLimit || !strings.HasPrefix(got.Body, "first") {
		t.Fatal(got.Truncated, len(got.Body))
	}
	req.Method = "HEAD"
	if got = runMockRequest(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }, req); got.Base64Body != "" || got.Status != 200 {
		t.Fatal(got)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{{ID: 1, Method: "GET", Path: "/fault", Type: "text", ResponseStatus: 200, Fault: models.ConnectionReset}}})
	got = callHTTPTester(t, s, `{"method":"GET","path":"/fault"}`, 200)
	if !got.Aborted || got.Status != 0 {
		t.Fatal(got)
	}
}
