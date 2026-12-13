package rest

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestWireMockWebhookMappings(t *testing.T) {
	const mapping = `{"request":{"urlPath":"/begin","method":"POST","headers":{"X-Async":{"equalTo":"yes"}}},"response":{"status":202},
	"serveEventListeners":[{"name":"webhook","parameters":{"method":"POST","url":"https://example.test/{{originalRequest.id}}","headers":{"Content-Type":"application/json"},"body":"{{originalRequest.body}}","delay":{"type":"fixed","milliseconds":40}}},{"name":"webhook","parameters":{"method":"GET","url":"https://example.test/completed"}}]}`
	vars := map[string]string{"project_id": "12"}
	importBundle := func(store *testStore, src string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		newTestService(store).ImportWireMock(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(src)), vars))
		return w
	}
	store := &testStore{}
	if w := importBundle(store, mapping); w.Code != 200 || len(store.saved) != 1 {
		t.Fatal(w.Code, w.Body)
	}
	s := store.saved[0]
	if len(s.Webhooks()) != 2 || s.Webhooks()[0].Delay.SampleMilliseconds() != 40 || s.RequestConditions.Headers["X-Async"].EqualTo == nil {
		t.Fatal(s.RequestConditions)
	}
	store.stubs = store.saved
	w := httptest.NewRecorder()
	newTestService(store).ExportWireMock(w, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"serveEventListeners"`)) {
		t.Fatal(w.Code, w.Body)
	}
	var exported wireBundle
	if err := json.Unmarshal(w.Body.Bytes(), &exported); err != nil || len(exported.Mappings) != 1 || len(exported.Mappings[0].Listeners) != 2 {
		t.Fatal(w.Body)
	}
	second := &testStore{}
	if result := importBundle(second, w.Body.String()); result.Code != 200 || !reflect.DeepEqual(second.saved[0].Webhooks(), s.Webhooks()) {
		t.Fatal(result.Code, result.Body)
	}
	for _, invalid := range []string{strings.Replace(mapping, `"name":"webhook"`, `"name":"unknown"`, 1), strings.Replace(mapping, `"milliseconds":40`, `"milliseconds":-1`, 1)} {
		empty := &testStore{}
		if result := importBundle(empty, `{"mappings":[`+mapping+","+invalid+`]}`); result.Code != 400 || empty.batchCalls != 0 {
			t.Fatal(result.Code, result.Body)
		}
	}
}
