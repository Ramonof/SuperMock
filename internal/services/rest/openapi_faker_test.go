package rest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestFakerImportGeneratesDocumentedFields(t *testing.T) {
	properties := map[string]any{}
	for key := range openAPIFakers {
		properties[key] = map[string]string{"type": "string", "x-faker": key}
	}
	props, _ := json.Marshal(properties)
	src := fmt.Sprintf(`{"openapi":"3.0.3","paths":{"/profile":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"type":"object","properties":%s}}}}}}}}}`, props)
	store, status := importExampleDocument(t, src)
	if status != 200 || len(store.saved) != 1 {
		t.Fatal(status)
	}
	var profile map[string]string
	if err := json.Unmarshal([]byte(store.saved[0].ResponseBody), &profile); err != nil {
		t.Fatal(err)
	}
	for key := range properties {
		if profile[key] == "" {
			t.Fatal(key)
		}
	}
	for key, pattern := range map[string]string{"address.state": "^[A-Z][a-z]+( [A-Za-z]+)*$", "country.code2": "^[A-Z]{2}$", "country.code3": "^[A-Z]{3}$", "currency.code": "^[A-Z]{3}$", "id.alphanumeric_id": "^[A-Za-z0-9]+$", "id.uuid": "^[a-f0-9-]{36}$", "uri.url": "^https?://"} {
		if !regexp.MustCompile(pattern).MatchString(profile[key]) {
			t.Fatal(key, profile[key])
		}
	}
	dob, err := time.Parse(time.DateOnly, profile["date_and_time.birthday"])
	if err != nil || dob.After(time.Now()) || dob.Before(time.Now().AddDate(-100, 0, 0)) {
		t.Fatal(dob, err)
	}
	for _, tc := range []struct {
		key    string
		future bool
	}{
		{"date_and_time.past_date_time", false},
		{"date_and_time.future_date_time", true},
	} {
		stamp, err := time.Parse(time.RFC3339Nano, profile[tc.key])
		if err != nil || stamp.After(time.Now()) != tc.future {
			t.Errorf("%s produced %q, error %v", tc.key, profile[tc.key], err)
		}
	}
	image, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(profile["avatar.image"], "data:image/png;base64,"))
	if err != nil || !strings.HasPrefix(string(image), "\x89PNG\r\n\x1a\n") {
		t.Fatal("invalid generated avatar", err)
	}
}

func TestFakerImportErrorsAndLiteralPrecedence(t *testing.T) {
	tpl := `{"openapi":"3.0.3","paths":{"/a":{"get":{"responses":{"200":{"content":{"application/json":{"schema":SCHEMA}}}}}}}}`
	for _, tc := range []struct {
		schema string
		status int
	}{
		{`{"type":"string","x-faker":"unknown.method"}`, 400},
		{`{"type":"string","x-faker":true}`, 400},
		{`{"type":"integer","x-faker":"id.uuid"}`, 400},
		{`{"type":"string","maxLength":2,"x-faker":"id.uuid"}`, 400},
		{`{"type":"string","example":"explicit","x-faker":"id.uuid"}`, 200},
	} {
		store, status := importExampleDocument(t, strings.Replace(tpl, "SCHEMA", tc.schema, 1))
		if status != tc.status || status == 400 && store.batchCalls != 0 || status == 200 && store.saved[0].ResponseBody != `"explicit"` {
			t.Fatal(tc, status, store.saved)
		}
	}
}

func TestOpenAPIInfersBirthdayForParametersAndNestedProperties(t *testing.T) {
	const doc = `openapi: 3.0.3
paths:
  /birthdays/{date_of_birth}:
    get:
      parameters:
        - {in: path, name: date_of_birth, required: true, schema: {type: string}}
      responses:
        '200':
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
                  properties:
                    date_of_birth: {type: string}
                    fixed: {type: object, properties: {date_of_birth: {type: string, example: explicit}}}
                    formatted: {type: object, properties: {date_of_birth: {type: string, format: email}}}
                    constrained: {type: object, properties: {date_of_birth: {type: string, maxLength: 3}}}
`
	store, status := importExampleDocumentWithQuery(t, doc, "?generateParameters=true")
	if status != 200 || len(store.saved) != 1 {
		t.Fatalf("import returned %d", status)
	}
	var rows []struct {
		DOB                           string `json:"date_of_birth"`
		Fixed, Formatted, Constrained map[string]string
	}
	if err := json.Unmarshal([]byte(store.saved[0].ResponseBody), &rows); err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	row := rows[0]
	now := time.Now().UTC()
	for _, value := range []string{row.DOB, strings.TrimPrefix(store.saved[0].Path, "/birthdays/")} {
		day, err := time.Parse(time.DateOnly, value)
		if err != nil || day.After(now) || day.Format(time.DateOnly) < now.AddDate(-99, 0, 0).Format(time.DateOnly) {
			t.Fatalf("invalid inferred birth date %q", value)
		}
	}
	if row.Fixed["date_of_birth"] != "explicit" || !strings.HasSuffix(row.Formatted["date_of_birth"], "@example.test") || len(row.Constrained["date_of_birth"]) > 3 {
		t.Fatal(row)
	}
}

func TestFakerOpenAPI31StringUnions(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: People, version: '1'}
paths:
  /people/{id}:
    get:
      parameters:
        - {name: id, in: path, required: true, schema: {type: ['null', string], x-faker: id.uuid}}
      responses:
        200:
          description: Person
          content:
            application/json:
              schema:
                type: object
                properties:
                  code: {type: [integer, string, 'null'], x-faker: country.code2}
                  user: {type: [string, 'null'], examples: [preferred], x-faker: name.first_name}
                  address: {type: [string, 'null'], x-faker: address.country_by_name.france}
`
	store, status := importExampleDocumentWithQuery(t, spec, "?generateParameters=true")
	if status != 200 || len(store.saved) != 1 {
		t.Fatal(status)
	}
	stub := store.saved[0]
	var person map[string]string
	if !regexp.MustCompile(`^/people/[0-9a-f-]{36}$`).MatchString(stub.Path) || json.Unmarshal([]byte(stub.ResponseBody), &person) != nil ||
		!regexp.MustCompile(`^[A-Z]{2}$`).MatchString(person["code"]) || person["user"] != "preferred" || person["address"] != "FR" {
		t.Fatal(stub.Path, stub.ResponseBody)
	}
	for _, replacement := range []string{"type: [integer, 'null']", "type: [string, 'null'], maxLength: 1"} {
		bad := strings.Replace(spec, "type: [integer, string, 'null']", replacement, 1)
		if store, status := importExampleDocumentWithQuery(t, bad, "?generateParameters=true"); status != 400 || store.batchCalls != 0 {
			t.Fatalf("%s: status=%d writes=%d", replacement, status, store.batchCalls)
		}
	}
}
