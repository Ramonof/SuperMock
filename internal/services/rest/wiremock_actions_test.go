package rest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func importWithActions(store *testStore, raw string) *httptest.ResponseRecorder {
	out := httptest.NewRecorder()
	req := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(raw)), map[string]string{"project_id": "1"})
	newTestService(store).ImportWireMock(out, req)
	return out
}

func TestPostServeActionsDeliverWebhook(t *testing.T) {
	ch := make(chan string, 2)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		ch <- strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("X-Order"), string(data)}, "|")
		w.WriteHeader(204)
	}))
	defer target.Close()
	t.Setenv("SUPERMOCK_WEBHOOK_ORIGINS", target.URL)
	doc := `{"request":{"method":"POST","urlPath":"/checkout"},"response":{"status":202},
        "postServeActions":{"webhook":{"method":"PATCH","url":"` + target.URL + `/events/{{originalRequest.query.ref}}","headers":{"X-Order":"{{originalRequest.headers.X-Order}}"},"body":"{{originalRequest.body}}","delay":{"type":"fixed","milliseconds":5}}}}`
	store := &testStore{}
	if out := importWithActions(store, doc); out.Code != 200 || len(store.saved) != 1 {
		t.Fatal(out.Code, out.Body)
	}
	store.stubs = store.saved
	req := httptest.NewRequest("POST", "/projects/1/checkout?ref=123", strings.NewReader("tea"))
	req.Header.Set("X-Order", "A-7")
	out := httptest.NewRecorder()
	newTestService(store).ServeStub(out, req)
	if out.Code != 202 {
		t.Fatal(out.Code, out.Body)
	}
	select {
	case got := <-ch:
		if got != "PATCH|/events/123|A-7|tea" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing callback")
	}
	t.Setenv("SUPERMOCK_WEBHOOK_ORIGINS", "")
	blocked := newTestService(store)
	hook := store.saved[0].Webhooks()[0]
	hook.URL, hook.Headers, hook.Body = target.URL, nil, ""
	if _, err := blocked.webhooks.prepare(hook, &templateRenderer{}); err == nil {
		t.Fatal("destination allowed without permission")
	}
}

const oldHook = `{"name":"webhook","parameters":{"method":"GET","url":"https://example.test/first"}}`
const actionStub = `{"request":{"urlPath":"/checkout"},"response":{"status":202},"postServeActions":`

func TestPostServeActionsArrayRoundTrip(t *testing.T) {
	modern := strings.Replace(oldHook, "first", "modern", 1)
	doc := actionStub + `[` + oldHook + `,` + strings.Replace(oldHook, "first", "second", 1) + `],"serveEventListeners":[` + modern + `]}`
	store := &testStore{}
	if out := importWithActions(store, doc); out.Code != 200 || len(store.saved) != 1 {
		t.Fatal(out.Code, out.Body)
	}
	hooks := store.saved[0].Webhooks()
	if len(hooks) != 3 || hooks[0].URL != "https://example.test/modern" || hooks[1].URL != "https://example.test/first" || hooks[2].URL != "https://example.test/second" {
		t.Fatal(hooks)
	}
	data, _, err := wireSnapshot(store.saved)
	if err != nil || strings.Contains(string(data), "postServeActions") {
		t.Fatal(string(data), err)
	}
	again := &testStore{}
	if out := importWithActions(again, string(data)); out.Code != 200 || !reflect.DeepEqual(again.saved[0].Webhooks(), hooks) {
		t.Fatal(out.Code, out.Body)
	}
	mappings, err := decodeWireMappings([]byte(actionStub + `[` + oldHook + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeCapture(mappings[0], 1); err == nil {
		t.Error("recording accepted an outbound action")
	}
}

func TestPostServeActionsValidateBeforeImport(t *testing.T) {
	good := actionStub + `{"webhook":{"method":"GET","url":"https://example.test"}}}`
	for _, bad := range []string{
		`null`, `42`, `{"custom":{}}`, `{"webhook":null}`, `{"webhook":{},"webhook":{"method":"GET","url":"https://example.test"}}`,
		`[{"name":"change-state","parameters":{}}]`, `[null]`, `[{"name":"webhook","other":true}]`,
		`{"webhook":{"method":"POST","url":"https://example.test","headers":{"Host":"other"}}}`,
		`{"webhook":{"method":"GET","url":"https://example.test","extra":true}}`,
		`[` + strings.Repeat(oldHook+",", 16) + oldHook + `]`,
		`[` + strings.Repeat(oldHook+",", 15) + oldHook + `],"serveEventListeners":[` + oldHook + `]`,
	} {
		doc := `{"mappings":[` + good + "," + actionStub + bad + `}]}`
		if !json.Valid([]byte(doc)) {
			t.Fatal(doc)
		}
		store := &testStore{}
		if out := importWithActions(store, doc); out.Code != 400 || store.batchCalls != 0 {
			t.Error(bad, out.Code, out.Body)
		}
	}
}

func TestPostServeActionsCreateMapping(t *testing.T) {
	const doc = actionStub + `{"webhook":{"method":"POST","url":"https://example.test/event"}}}`
	store := &testStore{}
	req := mux.SetURLVars(httptest.NewRequest("POST", "/api/v1/mock-apis/1/mappings", strings.NewReader(doc)), map[string]string{"scope": "mock-apis", "project_id": "1"})
	out := httptest.NewRecorder()
	newTestService(store).CreateMapping(out, req)
	var result wireMapping
	if out.Code != 201 || len(store.saved) != 1 || json.Unmarshal(out.Body.Bytes(), &result) != nil || len(result.Listeners) != 1 || result.Listeners[0].Name != "webhook" || strings.Contains(out.Body.String(), "postServeActions") {
		t.Fatal(out.Code, out.Body)
	}
}
