package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

const mbExample = `{"protocol":"http","name":"Stock","defaultResponse":{"statusCode":404,"headers":{"X-Service":"stock"},"body":"absent"},
"stubs":[{"predicates":[{"equals":{"method":"post","path":"/orders","headers":{"x-mode":"LIVE"},"query":{"view":"full"},"form":{"sku":"A B"}}}],"responses":[
{"is":{"statusCode":201,"body":{"ok":true},"headers":{"X-Stage":"first"}},"repeat":2},
{"is":{"statusCode":202,"body":"AP8=","_mode":"binary"}}]},
{"predicates":[{"startsWith":{"path":"/order"}}],"responses":[{"is":{"statusCode":409}}]}]}`

func importMB(store *testStore, source, query string) *httptest.ResponseRecorder {
	r := mux.SetURLVars(httptest.NewRequest("POST", "/mountebank"+query, strings.NewReader(source)), map[string]string{"project_id": "1"})
	out := httptest.NewRecorder()
	newTestService(store).ImportMountebank(out, r)
	return out
}

func TestMountebankImportsRoutesDefaultsAndResponseCycle(t *testing.T) {
	store := &testStore{}
	result := importMB(store, mbExample, "")
	if result.Code != 200 || len(store.saved) != 3 || store.batchCalls != 1 {
		t.Fatal(result.Code, result.Body.String(), store.saved)
	}
	const jsonBody = "{\n    \"ok\": true\n}"
	store.stubs = store.saved
	service := newTestService(store)
	for _, tc := range []struct {
		url, body, want string
		code            int
	}{
		{"/ORDERS?VIEW=FuLL", "SKU=a+b", jsonBody, 201}, {"/orders?view=full", "sku=A+B", jsonBody, 201},
		{"/orders?view=full", "sku=A+B", "\x00\xff", 202}, {"/orders?view=full", "sku=A+B", jsonBody, 201},
		{"/orders?view=full", "sku=other", "absent", 409}, {"/else", "", "absent", 404},
	} {
		r := httptest.NewRequest("POST", "/projects/1"+tc.url, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Mode", "live")
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.code || w.Body.String() != tc.want || (w.Header().Get("X-Service") == "stock") != (tc.code != 201) || (w.Header().Get("X-Stage") == "first") != (tc.code == 201) {
			t.Fatal(tc, w.Code, w.Body.String(), w.Header())
		}
	}
}

func TestMountebankSelectsImposterAndRejectsUnsupportedBatch(t *testing.T) {
	bundle := `{"imposters":[{"protocol":"tcp","stubs":[]},` + mbExample + `]}`
	for _, tc := range []struct {
		doc, query string
		status     int
	}{
		{bundle, "", 400}, {bundle, "?imposter=1", 400}, {bundle, "?imposter=2", 200}, {bundle, "?imposter=3", 400},
		{strings.Replace(mbExample, `{"is":{"statusCode":409}}`, `{"inject":"unsupported"}`, 1), "", 400},
		{strings.Replace(mbExample, `"startsWith"`, `"unknown"`, 1), "", 400},
		{strings.Replace(mbExample, `"repeat":2`, `"repeat":9000000000`, 1), "", 400},
		{strings.Replace(mbExample, `"repeat":2`, `"repeat":0`, 1), "", 400},
		{mbExample + "{}", "", 400},
	} {
		store := &testStore{}
		result := importMB(store, tc.doc, tc.query)
		if result.Code != tc.status || (store.batchCalls == 1) != (tc.status == 200) {
			t.Fatal(tc.query, result.Code, result.Body.String(), store.batchCalls)
		}
	}
	if r := importMB(&testStore{batchErr: storage.ErrConflict}, mbExample, ""); r.Code != 409 {
		t.Fatal(r.Code)
	}
}
