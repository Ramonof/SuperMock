package rest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type recordingTestStore struct {
	*testStore
	session models.ProxyRecording
}

func (s *recordingTestStore) ProxyRecording(_ context.Context, project int) (models.ProxyRecording, error) {
	if project != 1 {
		return models.ProxyRecording{}, nil
	}
	return s.session, nil
}
func (s *recordingTestStore) StartProxyRecording(_ context.Context, _ int, target, policy, rules string) (models.ProxyRecording, error) {
	if s.session.ID != 0 {
		return s.session, storage.ErrConflict
	}
	s.session = models.ProxyRecording{ID: 11, Target: target, DuplicatePolicy: policy, TransformationRules: rules}
	return s.session, nil
}
func (s *recordingTestStore) StopProxyRecording(_ context.Context, _ int, id int64) error {
	if s.session.ID != id {
		return storage.ErrConflict
	}
	s.session = models.ProxyRecording{}
	return nil
}
func (s *recordingTestStore) SaveStub(ctx context.Context, stub models.RestStub) (models.RestStub, error) {
	for _, existing := range s.stubs {
		if importRouteKey(stub) == importRouteKey(existing) {
			return models.RestStub{}, storage.ErrConflict
		}
	}
	saved, err := s.testStore.SaveStub(ctx, stub)
	s.stubs = append(s.stubs, saved)
	return saved, err
}

func TestProxyRecordingLiveAndOfflineReplay(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() == "/v1/go" {
			http.Redirect(w, r, "/somewhere", 302)
			return
		}
		if r.URL.RequestURI() != "/v1/order%2Fline?a=2&a=1" || r.Method != "POST" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Transient") != "" ||
			r.Header.Get("X-Trace") != "yes" {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.RequestURI())
		}
		input, _ := io.ReadAll(r.Body)
		if !json.Valid(input) {
			t.Errorf("invalid forwarded body")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Receipt", "123")
		w.Header().Add("X-Stage", "before, during")
		w.Header().Add("X-Stage", "after")
		w.Header().Set("Set-Cookie", "once=live")
		w.WriteHeader(201)
		w.Write([]byte{0, 255})
	}))
	defer upstream.Close()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", upstream.URL)
	store := &recordingTestStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	control := func(method, path, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(method, path, strings.NewReader(body)), map[string]string{"project_id": "1"})
		service.ManageProxyRecording(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	control("POST", "/", `{"target":"http://unconfigured.invalid"}`, 403)
	config := `{"target":` + strconv.Quote(upstream.URL+"/v1/") + `}`
	control("POST", "/", config, 200)
	control("POST", "/", config, 409)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Cookie", "private=true")
		r.Header.Set("Connection", "X-Transient")
		r.Header.Set("X-Transient", "drop")
		r.Header.Set("X-Trace", "yes")
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		return w
	}
	path := "/projects/1/order%2Fline?a=2&a=1"
	for _, disposition := range []string{"created", "conflict"} {
		w := call("POST", path, `{"n":1}`)
		if w.Code != 201 || w.Body.String() != "\x00\xff" || w.Header().Get("X-SuperMock-Recording") != disposition || w.Header().Get("Set-Cookie") == "" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
	}
	if w := call("GET", "/projects/1/go", ""); w.Code != 302 || w.Header().Get("Location") != "/somewhere" {
		t.Fatal(w)
	}
	if w := call("GET", "/projects/1/../admin", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w := call("POST", path, strings.Repeat("x", (1<<20)+1)); w.Code != 413 {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/projects/2/unrecorded", ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	control("DELETE", "/?id=99", "", 409)
	control("DELETE", "/?id=11", "", 200)
	upstream.Close()
	w := call("POST", path, `{ "n": 1.0 }`)
	if w.Code != 201 || w.Body.String() != "\x00\xff" || w.Header().Get("Set-Cookie") != "" || w.Header().Get("X-Receipt") != "123" || strings.Join(w.Header().Values("X-Stage"), "|") != "before, during|after" {
		t.Fatal(w)
	}
	if w := call("POST", path, `{"n":2}`); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "/projects/1/order%2Fline?a=1&a=2", `{"n":1}`); w.Code != 404 {
		t.Fatal(w.Code)
	}
}

func TestStoppingRecordingWhileAnUpstreamCallFinishes(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Write([]byte("captured"))
	}))
	defer upstream.Close()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", upstream.URL)
	store := &recordingTestStore{testStore: &testStore{}, session: models.ProxyRecording{ID: 11, Target: upstream.URL}}
	service := New(nil, store, store, store, store)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/pending", nil))
		done <- w
	}()
	<-started
	err := store.StopProxyRecording(context.Background(), 1, 11)
	close(release)
	w := <-done
	if err != nil || w.Code != 200 || w.Body.String() != "captured" || len(store.saved) != 1 {
		t.Fatal(w, err)
	}
	w = httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/pending", nil))
	if w.Code != 200 || w.Body.String() != "captured" || w.Header().Get("X-SuperMock-Recording") != "" {
		t.Fatal(w)
	}
}

func TestRecordingFailuresDoNotCreateStubs(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			w.Header().Set("Content-Length", "9876")
			return
		}
		w.Write([]byte(strings.Repeat("x", (5<<20)+1)))
	}))
	defer upstream.Close()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", upstream.URL)
	store := &recordingTestStore{testStore: &testStore{}, session: models.ProxyRecording{ID: 11, Target: upstream.URL}}
	service := New(nil, store, store, store, store)
	call := func(method, hop string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/projects/1/data", nil)
		r.Header.Set(recorderHop, hop)
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		return w
	}
	if w := call("GET", "1"); w.Code != 508 {
		t.Fatal(w.Code)
	}
	if w := call("GET", ""); w.Code != 502 || len(store.saved) != 0 {
		t.Fatal(w.Code, store.saved)
	}
	if w := call("HEAD", ""); w.Code != 200 || w.Header().Get("Content-Length") != "9876" {
		t.Fatal(w)
	}
	upstream.Close()
	if w := call("POST", ""); w.Code != 502 || len(store.saved) != 1 {
		t.Fatal(w)
	}
	store.session = models.ProxyRecording{}
	if w := call("HEAD", ""); w.Code != 200 || w.Header().Get("Content-Length") != "9876" {
		t.Fatal(w)
	}
}

func (s *recordingTestStore) ApplyProxyMappings(ctx context.Context, project int, session models.ProxyRecording, plan func([]models.RestStub) ([]models.RestStub, error)) (int, error) {
	if session != s.session {
		return 0, storage.ErrConflict
	}
	writer := captureStore{testStore: *s.testStore}
	n, err := writer.ApplyRecordedMappings(ctx, project, plan)
	s.stubs = writer.stubs
	return n, err
}

func TestProxyRecordingPolicies(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, strconv.Itoa(calls))
	}))
	defer upstream.Close()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", upstream.URL)
	for _, policy := range []string{"invalid", "overwrite", "ignore", "create_new", "create_scenarios"} {
		store := &recordingTestStore{testStore: &testStore{}}
		service := New(nil, store, store, store, store)
		data := `{"target":` + strconv.Quote(upstream.URL) + `,"duplicatePolicy":"` + policy + `"}`
		w := httptest.NewRecorder()
		service.ManageProxyRecording(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(data)), map[string]string{"project_id": "1"}))
		if policy == "invalid" {
			if w.Code != 400 || store.session.ID != 0 {
				t.Fatal(w)
			}
			continue
		}
		if w.Code != 200 || store.session.DuplicatePolicy != policy || !strings.Contains(w.Body.String(), policy) {
			t.Fatal(w)
		}
		var responses []string
		for i := 0; i < 2; i++ {
			w = httptest.NewRecorder()
			service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/capture", nil))
			want := "created"
			if i > 0 && policy == "overwrite" {
				want = "updated"
			}
			if i > 0 && policy == "ignore" {
				want = "ignored"
			}
			if w.Code != 200 || w.Header().Get("X-SuperMock-Recording") != want {
				t.Fatalf("%s: %v %s", policy, w, w.Body.String())
			}
			responses = append(responses, w.Body.String())
		}
		switch policy {
		case "overwrite":
			if len(store.stubs) != 1 || store.stubs[0].ResponseBody != responses[1] {
				t.Fatal(store.stubs)
			}
		case "ignore":
			if len(store.stubs) != 1 || store.stubs[0].ResponseBody != responses[0] {
				t.Fatal(store.stubs)
			}
		case "create_new":
			if len(store.stubs) != 2 || store.stubs[1].EffectivePriority() >= store.stubs[0].EffectivePriority() {
				t.Fatal(store.stubs)
			}
		case "create_scenarios":
			if len(store.stubs) != 2 || store.stubs[0].ScenarioRule() == nil || store.stubs[1].ScenarioRule() == nil || store.stubs[0].ScenarioRule().Next != store.stubs[1].ScenarioRule().Required {
				t.Fatal(store.stubs)
			}
		}
	}
}

func TestProxyTransformsPublicRequestBeforeDuplicatePolicy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/base/orders" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected upstream input")
		}
		w.WriteHeader(201)
		_, _ = io.WriteString(w, "live")
	}))
	defer upstream.Close()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", upstream.URL)
	store := &recordingTestStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	control := func(method, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(method, "/?id=11", strings.NewReader(body)), map[string]string{"project_id": "1"})
		service.ManageProxyRecording(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	config := func(raw string) string {
		return `{"target":"` + upstream.URL + `/base","duplicatePolicy":"ignore","stubTemplateTransformationRules":` + raw + `}`
	}
	for _, bad := range []string{`null`, `[]`, `[{}]`, `[{"template":{"response":{}}}]`, `[{"template":{"request":{"unknown":true}}}]`, `[{"template":{"request":{"urlPath":"/` + strings.Repeat("a", 65536) + `"}}}]`} {
		control("POST", config(bad), 400)
		if store.session.ID != 0 {
			t.Fatal("started invalid session")
		}
	}
	rules := `[{"filter":{"request":{"urlPath":"/orders"}},"template":{"request":{"urlPath":"/orders","headers":{"X-Plan":{"equalTo":"{{ recordedValue }}"}}}}}]`
	for _, out := range []string{control("POST", config(rules), 200), control("GET", "", 200)} {
		if !strings.Contains(out, `"ruleCount":1`) || strings.Contains(out, "X-Plan") {
			t.Fatal(out)
		}
	}
	call := func(plan, page string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/projects/1/orders?page="+page, nil)
		r.Header.Set("Authorization", "Bearer private")
		r.Header.Set("Cookie", "secret=private")
		if plan != "" {
			r.Header.Set("X-Plan", plan)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		return w
	}
	for _, tc := range []struct{ plan, page, out string }{{"", "1", "discarded"}, {"plus", "1", "created"}, {"plus", "2", "ignored"}, {"basic", "1", "created"}} {
		w := call(tc.plan, tc.page)
		if w.Code != 201 || w.Body.String() != "live" || w.Header().Get("X-SuperMock-Recording") != tc.out {
			t.Fatal(tc, w.Code, w.Header(), w.Body)
		}
	}
	if len(store.stubs) != 2 {
		t.Fatal(store.stubs)
	}
	control("DELETE", "", 200)
	if w := call("plus", "3"); w.Code != 201 || w.Body.String() != "live" {
		t.Fatal(w)
	}
	if w := call("other", "1"); w.Code != 404 {
		t.Fatal(w)
	}
	for _, private := range []string{`"headers":{"Authorization":{"equalTo":"{{recordedValue}}"}}`, `"cookies":{"secret":{"equalTo":"{{recordedValue}}"}}`} {
		control("POST", config(`[{"template":{"request":{`+private+`}}}]`), 200)
		w := call("plus", "9")
		if w.Code != 201 || w.Header().Get("X-SuperMock-Recording") != "discarded" || len(store.stubs) != 2 {
			t.Fatal(w, store.stubs)
		}
		control("DELETE", "", 200)
	}
}

func TestRecordedExchangeRetainsMultiValueFieldsWithoutCookies(t *testing.T) {
	headers := http.Header{
		"Link":       {`<https://example.test/first>; title="a, b"`, "<https://example.test/next>"},
		"set-cookie": {"token=private", "another=private"},
		"Date":       {"private"}, "x-supermock-recording": {"private"},
		"Connection": {"X-Metadata"}, "X-Metadata": {"private"},
	}
	data, err := RecordedExchangeMapping("GET", "/list", nil, 200, headers, []byte("ok"))
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal(err, string(data))
	}
	var m wireMapping
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(m.Response.Headers["Link"], "|"); got != strings.Join(headers.Values("Link"), "|") || len(m.Response.Headers) != 2 || m.Response.Headers.first("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatal(m.Response.Headers)
	}
	if headers.Get("X-Metadata") != "private" {
		t.Fatal("modified the live response")
	}
}

func TestLiveQueryRecordingAndReplay(t *testing.T) {
	const target = "/orders?view=short"
	const body = `{"region":"west"}`
	const result = `{"count":3}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != body || r.Method != "QUERY" || r.URL.RequestURI() != target || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("incorrect upstream request", err, r.Method, r.URL, r.Header, string(data))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "private=true")
		io.WriteString(w, result)
	}))
	defer up.Close()
	var mappings []json.RawMessage
	recorder, err := (LocalRecordingTarget{URL: up.URL}).Handler(func(_ context.Context, _ string, data []byte) (string, error) {
		mappings = append(mappings, data)
		return "created", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	send := func(h http.Handler, method, data string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer test-token")
		r.Header.Set("Cookie", "session=test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || want == 200 && w.Body.String() != result {
			t.Fatal(method, w.Code, w.Body)
		}
	}
	send(recorder, "TRACE", "", 405)
	send(recorder, "CONNECT", "", 405)
	send(recorder, "QUERY", body, 200)
	if len(mappings) != 1 || strings.Contains(string(mappings[0]), "private") {
		t.Fatal(mappings)
	}
	up.Close()
	bundle, err := json.Marshal(map[string]any{"mappings": mappings})
	if err != nil {
		t.Fatal(err)
	}
	playback, err := NewPlayback(bundle)
	if err != nil {
		t.Fatal(err)
	}
	send(playback, "QUERY", body, 200)
	send(playback, "QUERY", `{"region":"east"}`, 404)
	send(playback, "POST", body, 404)
}
