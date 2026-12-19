package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestDefaultStubValidatesOnlyBodyAndPreservesExplicitMatches(t *testing.T) {
	rows, err := compileOpenAPIWithDefaults([]byte(errorContract), 1, true, true, true)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	fallback := rows[2]
	if fallback.Path != "/orders/{id}" || fallback.ResponseStatus != 201 || fallback.QueryParams != "{}" || fallback.EffectivePriority() <= rows[0].EffectivePriority() || fallback.OpenAPISourceKey == nil {
		t.Fatal(fallback)
	}
	mapping, err := mappingFromStub(fallback)
	if err != nil {
		t.Fatal(err)
	}
	fallback, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(fallback.RequestConditions)
	if err != nil {
		t.Fatal(err)
	}
	var conditions models.RequestConditions
	if err := json.Unmarshal(encoded, &conditions); err != nil || conditions.OpenAPIValidBody == nil || conditions.OpenAPIValidBody.CheckParameters || len(conditions.Headers) != 0 {
		t.Fatal(string(encoded), err)
	}
	fallback.RequestConditions = &conditions
	fallback.ResponseBody = "fallback"
	rows[0].ID, fallback.ID = 1, 2
	service := newTestService(&testStore{stubs: []models.RestStub{fallback, rows[0]}})
	for _, tc := range []struct {
		id, region, body, want string
		status                 int
	}{
		{"abc", "east", `{"quantity":4}`, "created", 201},
		{"abc", "west", `{"quantity":4}`, "fallback", 201},
		{"other", "", `{"quantity":4}`, "fallback", 201},
		{"other", "", `{"quantity":4,"child":{"quantity":0}}`, "", 404},
		{"other", "", `{"quantity":4}bad`, "", 404},
		{"other", "", "", "", 404},
	} {
		r := httptest.NewRequest("POST", "/projects/1/orders/"+tc.id, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		if tc.region != "" {
			r.Header.Set("X-Region", tc.region)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status || tc.status == 201 && w.Body.String() != tc.want {
			t.Errorf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
}

func TestDefaultStubOnePerSuccessAndNoDefaultForErrorOnly(t *testing.T) {
	const document = `openapi: 3.0.3
info: {title: demo, version: '1'}
paths:
  /a:
    get:
      parameters:
        - {name: search, in: query, required: true, schema: {type: string, enum: [sample]}}
      responses:
        200: {description: ok}
        202: {description: queued}
    post:
      responses:
        400: {description: bad}
  /b:
    get:
      responses:
        default: {description: unknown}
  /c:
    get:
      responses:
        2XX: {description: done}
`
	off, err := compileOpenAPIStubs([]byte(document), 1, true, true)
	if err != nil || len(off) != 5 {
		t.Fatal(off, err)
	}
	rows, err := compileOpenAPIWithDefaults([]byte(document), 1, true, true, true)
	if err != nil || len(rows) != 7 {
		t.Fatal(rows, err)
	}
	for _, i := range []int{2, 6} {
		s := rows[i]
		if !strings.HasSuffix(s.Name, " [fallback]") || s.QueryParams != "{}" || s.Method != "GET" || s.ResponseStatus != 200 || s.RequestConditions != nil {
			t.Fatal(s)
		}
	}
	changed, err := compileOpenAPIWithDefaults([]byte(strings.Replace(document, "200:", "201:", 1)), 1, true, true, true)
	if err != nil || *changed[2].OpenAPISourceKey != *rows[2].OpenAPISourceKey || changed[2].ResponseStatus != 201 {
		t.Fatal(changed, err)
	}
}
