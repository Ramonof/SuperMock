package rest

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestOpenAPIInferredParametersAndNestedValues(t *testing.T) {
	const doc = `openapi: 3.0.3
paths:
  /people/{countryCode}:
    get:
      parameters:
        - {name: countryCode, in: path, required: true, schema: {type: string}}
        - {name: email_address, in: query, required: true, schema: {type: string}}
      responses:
        '200':
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
                  properties:
                    first-name: {type: string}
                    familyName: {type: string}
                    country_code3: {type: string}
                    currencyCode: {type: string}
                    companyName: {type: string}
                    created_at: {type: string}
                    dob: {type: string}
                    website: {type: string}
                    ip_address: {type: string}
                    userName: {type: string}
                    email: {type: string, format: uuid}
                    phone: {type: string, example: custom}
                    city: {type: string, default: local}
                    date: {type: string, enum: [today]}
                    UUID: {type: string, x-faker: country.code2}
                    birthDate: {type: string, maxLength: 3}
                    unrelated: {type: string}
`
	store, status := importExampleDocumentWithQuery(t, doc, "?generateParameters=true")
	if status != 200 || len(store.saved) != 1 {
		t.Fatal(status)
	}
	stub := store.saved[0]
	params := map[string]string{}
	if !regexp.MustCompile(`^/people/[A-Z]{2}$`).MatchString(stub.Path) || json.Unmarshal([]byte(stub.QueryParams), &params) != nil || !strings.HasSuffix(params["email_address"], "@example.test") {
		t.Fatal(stub.Path, params)
	}
	store.stubs = store.saved
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/projects/1"+stub.Path+"?email_address="+url.QueryEscape(params["email_address"]), nil)
	newTestService(store).ServeStub(w, req)
	var rows []map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	row := rows[0]
	for _, key := range []string{"first-name", "familyName", "companyName", "userName"} {
		if row[key] == "" || strings.HasPrefix(row[key], "sample-") {
			t.Errorf("%s: %q", key, row[key])
		}
	}
	for field, pattern := range map[string]string{
		"country_code3": "^[A-Z]{3}$", "currencyCode": "^[A-Z]{3}$", "website": `^https://example\.test/`,
		"ip_address": `^192\.0\.2\.[0-9]+$`, "email": "^[a-f0-9-]{36}$", "UUID": "^[A-Z]{2}$", "unrelated": "^sample-",
	} {
		if !regexp.MustCompile(pattern).MatchString(row[field]) {
			t.Errorf("%s: %q", field, row[field])
		}
	}
	if _, err := time.Parse(time.DateOnly, row["dob"]); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.RFC3339, row["created_at"]); err != nil {
		t.Fatal(err)
	}
	if row["phone"] != "custom" || row["city"] != "local" || row["date"] != "today" || len(row["birthDate"]) > 3 {
		t.Fatal(row)
	}
}

func TestOpenAPIInferenceChecksSchemaAndBudget(t *testing.T) {
	for field := range inferredOpenAPIFakers {
		if _, ok := inferOpenAPIString(openapi3.NewStringSchema(), field); !ok {
			t.Fatalf("unusable inference rule %s", field)
		}
	}
	s := openapi3.NewStringSchema().WithPattern("^X{3}$")
	if _, ok := inferOpenAPIString(s, "email"); ok {
		t.Fatal("schema mismatch should fall back")
	}
	budget := sampleBudget{nodes: 2, bytes: 3}
	if _, err := budget.generate(openapi3.NewStringSchema(), "email"); err != errSampleLimit {
		t.Fatalf("budget error: %v", err)
	}
}
