package rest

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestRepeatedResponseHeadersWireMockRoundTrip(t *testing.T) {
	const mapping = `{"request":{"urlPath":"/cookies","method":"GET"},"response":{"status":201,"headers":{"Set-Cookie":["id=one; Expires=Wed, 21 Oct 2037 07:28:00 GMT","theme=dark"],"X-Label":["first","second","first"],"X-Single":"ok"},"body":"saved"}}`
	var m wireMapping
	if err := json.Unmarshal([]byte(mapping), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	out, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil || !bytes.Contains(raw, []byte(`"X-Single":"ok"`)) || !bytes.Contains(raw, []byte(`"X-Label":["first","second","first"]`)) {
		t.Fatal(string(raw), err)
	}
	handler, err := NewPlayback(append(append([]byte(`{"mappings":[`), raw...), ']', '}'))
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/cookies", nil))
	if w.Code != 201 || w.Body.String() != "saved" || !slices.Equal(w.Header().Values("Set-Cookie"), []string{"id=one; Expires=Wed, 21 Oct 2037 07:28:00 GMT", "theme=dark"}) || !slices.Equal(w.Header().Values("X-Label"), []string{"first", "second", "first"}) {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestRepeatedHeaderTemplatesAreAtomic(t *testing.T) {
	stub := models.RestStub{Name: "session", Method: "POST", Path: "/session", Type: "template", ResponseBody: "ok", ResponseHeaders: `{"Set-Cookie":["id={{request.query.id}}","user={{{request.body}}}"],"X-Other":"ok"}`}
	if err := validateRestStub(stub); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"alice", "bad\r\nInjected: yes", strings.Repeat("x", 64<<10)} {
		w := httptest.NewRecorder()
		newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("POST", "/projects/1/session?id=42", strings.NewReader(body)))
		if body == "alice" {
			if w.Code != 200 || !slices.Equal(w.Header().Values("Set-Cookie"), []string{"id=42", "user=alice"}) {
				t.Fatal(w.Code, w.Header(), w.Body.String())
			}
		} else if w.Code < 400 || len(w.Header().Values("Set-Cookie")) > 0 || w.Header().Get("X-Other") != "" {
			t.Fatal("partial response", w.Code)
		}
	}
}

func TestRepeatedHeaderValidation(t *testing.T) {
	for _, raw := range []string{`null`, `{"X":[] }`, `{"X":[null]}`, `{"X":null}`, `{"X":["ok",42]}`, `{"X":["ok",["a"]]}`, `{"X":["ok","bad\nvalue"]}`, `{"X":"x","x":"y"}`, `{"X":"x","X":"y"}`, `{"bad name":"x"}`, `{"Content-Type":["a","b"]}`, `{"content-length":["1","2"]}`, `{"Transfer-Encoding":["chunked","gzip"]}`, `{"X":["ok","{{unknown}}"]}`} {
		stub := models.RestStub{Name: "bad", Method: "GET", Path: "/bad", Type: "template", ResponseHeaders: raw}
		if err := validateRestStub(stub); err == nil {
			t.Error("accepted", raw)
		}
	}
}

func TestRepeatedHeadersOpenAPIRoundTrip(t *testing.T) {
	stub := models.RestStub{Name: "example", Method: "GET", Path: "/example", Type: "text", ResponseBody: "order", ResponseHeaders: `{"X-Test":["one","two"],"content-type":"text/custom"}`}
	w := httptest.NewRecorder()
	vars := map[string]string{"project_id": "1"}
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ExportOpenAPI(w, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars))
	var out bytes.Buffer
	if err := json.Compact(&out, w.Body.Bytes()); err != nil || !strings.Contains(out.String(), `"example":["one","two"]`) || !strings.Contains(out.String(), `"text/custom":{"example":"order"}`) {
		t.Fatal(err, w.Body.String())
	}
	store := &testStore{}
	imported := httptest.NewRecorder()
	newTestService(store).ImportOpenAPI(imported, mux.SetURLVars(httptest.NewRequest("POST", "/", w.Body), vars))
	if imported.Code != 200 || len(store.saved) != 1 || store.saved[0].ResponseHeaders != stub.ResponseHeaders {
		t.Fatal(imported.Code, imported.Body.String(), store.saved)
	}
}
