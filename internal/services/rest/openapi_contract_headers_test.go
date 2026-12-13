package rest

import (
	"net/http/httptest"
	"testing"
)

func TestContractHeaderParametersSelectResponse(t *testing.T) {
	const doc = `openapi: 3.0.3
info: {title: Items, version: '1'}
paths:
  /stock:
    parameters:
      - {$ref: '#/components/parameters/Region'}
    get:
      parameters:
        - {in: header, name: X-Mode, schema: {type: string}}
        - {in: header, name: Accept, required: true, schema: {type: string}}
        - {in: header, name: Authorization, required: true, schema: {type: string}}
        - {in: header, name: Content-Type, required: true, schema: {type: string}}
      responses:
        200:
          description: Stock
          content:
            text/plain:
              examples:
                a: {value: east}
                b: {value: west, x-parameter-values: {x-region: west, X-Mode: verbose}}
components:
  parameters:
    Region: {in: header, name: x-region, required: true, example: east, schema: {type: string}}
`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 2 {
		t.Fatal(stubs, err)
	}
	for i := range stubs {
		stubs[i].ID = i + 1
	}
	svc := newTestService(&testStore{stubs: stubs})
	for _, tc := range []struct {
		region, mode string
		status       int
		body         string
	}{
		{"east", "", 200, "east"}, {"west", "verbose", 200, "west"},
		{"west", "", 404, ""}, {"", "", 404, ""},
	} {
		req := httptest.NewRequest("GET", "/projects/1/stock", nil)
		if tc.region != "" {
			req.Header.Set("X-Region", tc.region)
		}
		if tc.mode != "" {
			req.Header.Set("X-Mode", tc.mode)
		}
		w := httptest.NewRecorder()
		svc.ServeStub(w, req)
		if w.Code != tc.status || (tc.status == 200 && w.Body.String() != tc.body) {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
}

func TestOpenAPIHeaderSerialization(t *testing.T) {
	explode := true
	for _, tc := range []struct {
		name, style, raw string
		explode          *bool
		want             string
		valid            bool
	}{
		{"X-Codes", "simple", `[1,2]`, nil, "1,2", true},
		{"X-Flags", "", `{"b":false,"a":"x y"}`, nil, "a,x y,b,false", true},
		{"X-Flags", "simple", `{"b":false,"a":"x y"}`, &explode, "a=x y,b=false", true},
		{"Bad Name", "", `"ok"`, nil, "", false},
		{"X-Value", "", `"line\r\nbreak"`, nil, "", false},
		{"X-Value", "form", `"ok"`, nil, "", false},
	} {
		got, err := serializeHeaderParameter(&importParameter{Name: tc.name, Style: tc.style, Explode: tc.explode}, []byte(tc.raw))
		if (err == nil) != tc.valid || got != tc.want {
			t.Fatalf("%+v: %q %v", tc, got, err)
		}
	}
}
