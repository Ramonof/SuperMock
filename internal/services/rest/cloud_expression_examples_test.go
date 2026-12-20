package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

// Exercise the scenarios from the Cloud expression matcher guide on both
// sides of a mapping export. Matching must leave the body available to the template.
func TestCloudExpressionExamples(t *testing.T) {
	type example struct {
		query, body, header string
		status              int
		want                string
	}
	const event = `{"value":"confirmed","when":"2024-02-29T00:15+02"}`
	for _, tc := range []struct {
		name, expression, output string
		cases                    []example
	}{
		{"event dates",
			`{{lt request.query.since.[0] request.query.until.[0]}}`,
			`{{date (parseDate (jsonPath request.body '$.when')) timezone='UTC' format='yyyy-MM-dd HH:mm'}} {{jsonPath request.body '$.value'}}`,
			[]example{
				{"since=2024-02-28T23:00:00.000Z&until=2024-02-29T00:00:00.000Z", event, "", 202, "2024-02-28 22:15 confirmed"},
				{"since=2024-02-29T00:00:00.000Z&until=2024-02-29T00:00:00.000Z", event, "", 404, ""},
				{"since=2024-03-01T00:00:00.000Z&until=2024-02-29T00:00:00.000Z", event, "", 404, ""},
			}},
		{"invalid search fields",
			`{{or
 (not (matches request.query.region.[0] '^[A-Z]{2}$'))
 (not (matches request.query.year.[0] '^\d{4}$'))
 (not (matches request.query.active.[0] '^(true|false)$'))
 }}`, `{{jsonPath request.body '$.reason' default='invalid'}}`,
			[]example{
				{"region=US&year=2024&active=true", "{}", "", 404, ""},
				{"region=USA&year=2024&active=false", "{}", "", 202, "invalid"},
				{"region=DE&year=20x4&active=false", `{"reason":"year"}`, "", 202, "year"},
			}},
		{"currency thresholds",
			`{{or
 (and (eq (jsonPath request.body '$.currency') 'EUR') (gte (jsonPath request.body '$.amount') 80))
 (and (eq (jsonPath request.body '$.currency') 'CAD') (gte (jsonPath request.body '$.amount') 60))
 }}`, `{{jsonPath request.body '$.currency'}} {{jsonPath request.body '$.amount'}}`,
			[]example{
				{"", `{"currency":"EUR","amount":80}`, "", 202, "EUR 80"},
				{"", `{"currency":"EUR","amount":79.99}`, "", 404, ""},
				{"", `{"currency":"CAD","amount":60.25}`, "", 202, "CAD 60.25"},
				{"", `{"currency":"GBP","amount":200}`, "", 404, ""},
			}},
		{"alternate headers",
			`{{or (matches (val request.headers.X-Code.[0] or='') '^unit-[0-9]+$') (matches (val request.headers.X-Mode.[0] or='') '^demo$')}}`, `{{jsonPath request.body '$.value'}}`,
			[]example{
				{"", event, "unit-18", 202, "confirmed"},
				{"", event, "X-Mode:demo", 202, "confirmed"},
				{"", event, "other", 404, ""},
			},
		},
		{"header and payload",
			`{{eq (val request.headers.X-Code.[0] or='') (jsonPath request.body '$.ref')}}`, `{{jsonPath request.body (join '$.' request.query.field.first '') default='not supplied'}}`,
			[]example{
				{"field=value", `{"ref":"a12","value":9007199254740993}`, "a12", 202, "9007199254740993"},
				{"field=value", `{"ref":"a12"}`, "a12", 202, "not supplied"},
				{"field=value", `{"ref":"a12"}`, "b12", 404, ""},
				{"field=value", `{"ref":"a12"}`, "", 404, ""},
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := models.RestStub{ID: 1, ProjectId: 1, Name: tc.name, Method: "POST", Path: "/check", Type: "template", ResponseStatus: 202, ResponseBody: tc.output, RequestConditions: &models.RequestConditions{Expression: &tc.expression}}
			wire, err := mappingFromStub(stub)
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(map[string]any{"mappings": []wireMapping{wire}})
			if err != nil {
				t.Fatal(err)
			}
			runner, err := NewPlayback(data)
			if err != nil {
				t.Fatal(err)
			}
			service := newTestService(&testStore{stubs: []models.RestStub{stub}})
			for _, ex := range tc.cases {
				for _, target := range []string{"/check", "/projects/1/check"} {
					req := httptest.NewRequest("POST", target+"?"+ex.query, strings.NewReader(ex.body))
					if name, value, ok := strings.Cut(ex.header, ":"); ok {
						req.Header.Set(name, value)
					} else if ex.header != "" {
						req.Header.Set("X-Code", ex.header)
					}
					w := httptest.NewRecorder()
					if target == "/check" {
						runner.ServeHTTP(w, req)
					} else {
						service.ServeStub(w, req)
					}
					if w.Code != ex.status || ex.status == 202 && w.Body.String() != ex.want {
						t.Errorf("%s %+v: %d %q", target, ex, w.Code, w.Body.String())
					}
				}
			}
		})
	}
}
