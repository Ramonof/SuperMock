package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

const contractOutcomes = `openapi: 3.0.3
info: {title: Items, version: '1'}
paths:
  /stock:
    get:
      operationId: stock
      responses:
        200:
          description: Available
          content:
            application/json:
              examples:
                a: {value: {qty: 1}}
                b: {value: {qty: 2}}
            text/plain:
              example: available
        304: {description: Cached}
        503:
          description: Unavailable
          content:
            text/plain: {example: unavailable}
`

func TestContractGeneratesAllResponseOutcomes(t *testing.T) {
	stubs, err := compileOpenAPIStubs([]byte(contractOutcomes), 1, true, true)
	if err != nil || len(stubs) != 5 {
		t.Fatal(len(stubs), err)
	}
	keys := map[string]bool{}
	names := map[string]bool{}
	for i := range stubs {
		s := &stubs[i]
		if s.OpenAPISourceKey == nil || keys[*s.OpenAPISourceKey] || names[s.Name] {
			t.Fatalf("duplicate generated outcome: %+v", s)
		}
		keys[*s.OpenAPISourceKey] = true
		names[s.Name] = true
		s.ID = i + 1
	}
	service := newTestService(&testStore{stubs: stubs})
	for _, tc := range []struct {
		accept, tag string
		status      int
		body        string
	}{
		{"", "", 200, `{"qty":1}`}, {"TEXT/PLAIN", "", 200, "available"}, {"", "12345", 304, ""}, {"text/plain", "12345", 304, ""}, {"", "other", 200, `{"qty":1}`},
	} {
		r := httptest.NewRequest("GET", "/projects/1/stock", nil)
		r.Header.Set("Accept", tc.accept)
		if tc.tag != "" {
			r.Header.Set("If-None-Match", tc.tag)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
	found := false
	for _, s := range stubs {
		if s.ResponseStatus == 503 && s.ResponseBody == "unavailable" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing error outcome")
	}
	imported, err := openAPIStubs([]byte(contractOutcomes), 1, false)
	if err != nil || len(imported) != 1 || imported[0].OpenAPISourceKey != nil || imported[0].ResponseStatus != 200 {
		t.Fatal(imported, err)
	}
}

func TestContractResponseClassesAndDefault(t *testing.T) {
	const source = `openapi: 3.0.3
info: {title: Items, version: '1'}
paths:
  /items:
    get:
      responses:
        200: {description: Exact, content: {text/plain: {example: exact}}}
        2XX: {description: Success, content: {text/plain: {schema: {type: string, enum: [range]}}}}
        5XX: {description: Server error, content: {text/plain: {example: server}}}
        default: {description: Fallback, content: {text/plain: {schema: {type: string, enum: [fallback]}}}}
`
	stubs, err := compileOpenAPIStubs([]byte(source), 1, true, true)
	if err != nil || len(stubs) != 4 {
		t.Fatal(stubs, err)
	}
	for i, want := range []struct {
		status int
		body   string
	}{{200, "exact"}, {201, "range"}, {500, "server"}, {400, "fallback"}} {
		if stubs[i].ResponseStatus != want.status || stubs[i].ResponseBody != want.body {
			t.Fatalf("%d: %+v", i, stubs[i])
		}
	}
	next, err := compileOpenAPIStubs([]byte(strings.Replace(source, "200: {description: Exact", "201: {description: Exact", 1)), 1, true, true)
	if err != nil || next[1].ResponseStatus != 200 || *next[1].OpenAPISourceKey != *stubs[1].OpenAPISourceKey {
		t.Fatal(next, err)
	}
}
