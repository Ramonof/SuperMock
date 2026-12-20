package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

const cookieContract = `openapi: 3.0.3
info: {title: Shop, version: '1'}
paths:
  /stock:
    parameters:
      - {$ref: '#/components/parameters/Region'}
    get:
      parameters:
        - {in: cookie, name: mode, schema: {type: string}}
        - {in: cookie, name: tier, required: true, example: 2, schema: {type: integer}}
      responses:
        200:
          description: Stock
          content:
            text/plain:
              examples:
                a: {value: east}
                b: {value: west, x-parameter-values: {Region: west, mode: verbose}}
components:
  parameters:
    Region: {in: cookie, name: Region, required: true, schema: {type: string, default: east}}
`

func TestContractCookieParametersSelectResponse(t *testing.T) {
	for _, defaults := range []bool{false, true} {
		stubs, err := compileOpenAPIWithDefaults([]byte(cookieContract), 1, true, true, defaults)
		if err != nil {
			t.Fatal(err)
		}
		if defaults && (len(stubs) != 3 || stubs[2].RequestConditions.Count() != 0) {
			t.Fatalf("fallback retained parameter constraints: %+v", stubs)
		}
		for i := range stubs {
			stubs[i].ID = i + 1
		}
		svc := newTestService(&testStore{stubs: stubs})
		for _, tc := range []struct{ cookie, body string }{
			{"tier=2; Region=east; mode=anything", "east"},
			{"Region=west; tier=2; mode=verbose", "west"},
			{"Region=west; tier=2", ""},
			{"region=east; tier=2", ""},
			{"Region=east; tier=3", ""},
			{"Region=east", ""},
			{"", ""},
		} {
			req := httptest.NewRequest("GET", "/projects/1/stock?Region=east&tier=2", nil)
			req.Header.Set("Cookie", tc.cookie)
			w := httptest.NewRecorder()
			svc.ServeStub(w, req)
			want := tc.body
			if defaults && want == "" {
				want = "east"
			}
			if want == "" && w.Code != 404 || want != "" && (w.Code != 200 || w.Body.String() != want) {
				t.Errorf("defaults=%v Cookie=%q got %d %q, want %q", defaults, tc.cookie, w.Code, w.Body.String(), want)
			}
		}
	}
}

func TestContractCookieSerialization(t *testing.T) {
	const original = "example: 2, schema: {type: integer}"
	for _, tc := range []struct{ definition, want string }{
		{"example: false, schema: {type: boolean}", "false"},
		{"style: form, explode: false, example: [2, 3], schema: {type: array, items: {type: integer}}", "2,3"},
		{"explode: false, example: {z: true, a: 3}, schema: {type: object}", "a,3,z,true"},
		{"example: '2; other=3', schema: {type: string}", ""},
		{"example: [2, 3], schema: {type: array, items: {type: integer}}", ""},
		{"explode: false, example: ['a,b', c], schema: {type: array, items: {type: string}}", ""},
		{"style: simple, example: 2, schema: {type: integer}", ""},
	} {
		doc := strings.Replace(cookieContract, original, tc.definition, 1)
		stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
		if tc.want == "" {
			if err == nil || len(stubs) != 0 {
				t.Errorf("accepted %s", tc.definition)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		m := stubs[0].RequestConditions.Cookies["tier"]
		if m.EqualTo == nil || *m.EqualTo != tc.want {
			t.Errorf("%s: %+v", tc.definition, m)
		}
	}
}

func TestContractCookieValidationAndSelection(t *testing.T) {
	const doc = `openapi: 3.1.0
info: {title: Stock, version: '1'}
paths:
  /stock:
    get:
      parameters:
        - {in: cookie, name: ids, required: true, style: form, explode: false, example: [2, 3], schema: {type: array, items: {type: integer}}}
      responses:
        200: {description: Found}
        400: {description: Invalid}
`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil {
		t.Fatal(err)
	}
	for i := range stubs {
		stubs[i].ID = i + 1
	}
	svc := newTestService(&testStore{stubs: stubs})
	for cookie, status := range map[string]int{`ids="2,3"`: 200, "ids=2,3": 200, "ids=3,2": 404, "ids=x,3": 400, "": 400} {
		req := httptest.NewRequest("GET", "/projects/1/stock", nil)
		req.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		svc.ServeStub(w, req)
		if w.Code != status {
			t.Errorf("Cookie=%q got %d, want %d", cookie, w.Code, status)
		}
	}
}
