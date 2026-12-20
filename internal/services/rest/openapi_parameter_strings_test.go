package rest

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestOpenAPIShortParametersDistinguishExamples(t *testing.T) {
	const doc = `openapi: 3.0.3
paths:
  /trips/{tripId}:
    delete:
      parameters:
        - {in: path, name: tripId, required: true, schema: {type: string, minLength: 2, maxLength: 2}}
      responses:
        200:
          content:
            text/plain:
              examples:
                alpha: {value: first}
                beta: {value: second}
                gamma: {value: third}
`
	store, status := importExampleDocumentWithQuery(t, doc, "?generateParameters=true")
	if status != 200 || len(store.saved) != 3 {
		t.Fatalf("status=%d stubs=%d", status, len(store.saved))
	}
	store.stubs = store.saved
	svc := newTestService(store)
	for _, stub := range store.saved {
		if !regexp.MustCompile(`^/trips/[a-z0-9]{2}$`).MatchString(stub.Path) {
			t.Fatal(stub.Path)
		}
		req := httptest.NewRequest("DELETE", "/projects/1"+stub.Path, nil)
		w := httptest.NewRecorder()
		svc.ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != stub.ResponseBody {
			t.Fatalf("%s: %d %s", stub.Path, w.Code, w.Body.String())
		}
	}
}

func TestOpenAPIParameterStringBounds(t *testing.T) {
	const doc = `openapi: 3.1.0
info: {title: Trips, version: '1'}
paths:
  /trips/{tripId}:
    get:
      parameters:
        - {in: path, name: tripId, required: true, schema: {type: string}}
        - {in: header, name: X-Code, required: true, schema: {type: string, minLength: 2, maxLength: 5}}
        - {in: cookie, name: segment, required: true, schema: {type: [string, 'null'], maxLength: 1}}
        - {in: query, name: token, required: true, schema: {type: string, minLength: 222, maxLength: 222}}
        - {in: query, name: status, required: true, schema: {type: string, enum: [a]}}
      responses:
        200:
          description: ok
          content:
            application/json:
              schema: {type: string}
`
	lengths := map[int]bool{}
	for range 12 {
		stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
		if err != nil || len(stubs) != 1 {
			t.Fatal(err)
		}
		stub := stubs[0]
		id := strings.TrimPrefix(stub.Path, "/trips/")
		lengths[len(id)] = true
		var query map[string]string
		if err := json.Unmarshal([]byte(stub.QueryParams), &query); err != nil {
			t.Fatal(err)
		}
		for pattern, value := range map[string]string{
			"^[a-z0-9]{3,200}$": id,
			"^[a-z0-9]{2,5}$":   *stub.RequestConditions.Headers["X-Code"].EqualTo,
			"^[a-z0-9]$":        *stub.RequestConditions.Cookies["segment"].EqualTo,
			"^[a-z0-9]{222}$":   query["token"],
			"^a$":               query["status"],
			`^"sample-`:         stub.ResponseBody,
		} {
			if !regexp.MustCompile(pattern).MatchString(value) {
				t.Errorf("%q does not match %s", value, pattern)
			}
		}
	}
	if len(lengths) < 2 {
		t.Fatal("always generated a fixed-length ID")
	}
	for _, bounds := range []string{"minLength: 1048577", "minLength: 4, maxLength: 3"} {
		if _, err := compileOpenAPIStubs([]byte(strings.Replace(doc, "minLength: 222, maxLength: 222", bounds, 1)), 1, true, true); err == nil {
			t.Errorf("accepted %s", bounds)
		}
	}
}
