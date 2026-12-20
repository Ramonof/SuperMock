package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

const emptyPrototype = `openapi: 3.0.3
info: {title: Test, version: '1', x-owner: Billing}
paths: {}
`

func projectExample(t *testing.T, document string, stub models.RestStub) string {
	t.Helper()
	result, err := prototypeDocument(context.Background(), models.OpenAPIContract{Document: document, ValidateResponses: true}, stub)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPrototypePreservesMetadataAndMergesExamples(t *testing.T) {
	stub := models.RestStub{ID: 12, Name: "paid", Method: "POST", Path: "/bills/{id}", Type: "json", ResponseBody: `{"qty":1,"tags":["a"],"id":9007199254740993}`, ResponseStatus: 201, ResponseHeaders: `{"content-type":"application/vnd.bill+json; charset=utf-8"}`, QueryParams: `{"department":"internal-value"}`}
	doc := projectExample(t, emptyPrototype, stub)
	if !strings.Contains(doc, "9007199254740993") || strings.Contains(doc, "internal-value") {
		t.Fatal(doc)
	}
	stub.ResponseBody = `{"qty":2,"tags":["b"]}`
	doc = projectExample(t, doc, stub)
	if strings.Contains(doc, "9007199254740993") {
		t.Fatal("stale example")
	}
	stub.ID, stub.Name, stub.ResponseBody = 13, "other", `{"qty":1.5,"extra":true}`
	doc = projectExample(t, doc, stub)
	if doc != projectExample(t, doc, stub) {
		t.Fatal("repeat changed document")
	}
	var root specObject
	if err := json.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatal(err)
	}
	if specChild(root, "info")["x-owner"] != "Billing" {
		t.Fatal(doc)
	}
	op := specChild(specChild(specChild(root, "paths"), stub.Path), "post")
	params := op["parameters"].([]any)
	if len(params) != 2 || params[0].(specObject)["required"] != true || params[1].(specObject)["name"] != "department" {
		t.Fatal(params)
	}
	entry := specChild(specChild(specChild(specChild(op, "responses"), "201"), "content"), "application/vnd.bill+json")
	props := specChild(specChild(entry, "schema"), "properties")
	if len(specChild(entry, "examples")) != 2 || specChild(props, "qty")["type"] != "number" || specChild(props, "extra")["type"] != "boolean" || specChild(specChild(props, "tags"), "items")["type"] != "string" {
		t.Fatal(doc)
	}
	specChild(entry, "examples")["authored"] = specObject{"value": specObject{"qty": 3}}
	authored, _ := json.Marshal(root)
	imported, err := compileOpenAPIStubs(authored, 1, true, true)
	if err != nil || len(imported) != 1 || !strings.Contains(imported[0].ResponseBody, "qty") {
		t.Fatal(imported, err)
	}
	stub.Method, stub.ResponseStatus = "DELETE", 204
	doc = projectExample(t, doc, stub)
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 0 {
		t.Fatalf("created duplicates: %+v: %v", stubs, err)
	}
}

func TestPrototypeKeepsExistingConstraintsAndUpdatesGeneratedExample(t *testing.T) {
	doc := `{"openapi":"3.0.3","info":{"title":"X","version":"1"},"paths":{"/b/{id}":{"get":{"parameters":[{"in":"path","name":"id","required":true,"schema":{"type":"integer","enum":[3]}}],"responses":{"200":{"description":"Keep","content":{"text/plain":{"schema":{"type":"string","maxLength":6},"example":"before"}}}}}}}}`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 1 {
		t.Fatal(stubs, err)
	}
	stub := stubs[0]
	stub.ResponseBody = "after"
	doc = projectExample(t, doc, stub)
	moved := stub
	moved.Path = "/other"
	moved.ResponseBody = "moved"
	newDoc := projectExample(t, doc, moved)
	if !strings.Contains(newDoc, "/other") || !strings.Contains(newDoc, "after") {
		t.Fatal(newDoc)
	}
	if strings.Contains(doc, "/b/3") || strings.Contains(doc, "before") || !strings.Contains(doc, "Keep") {
		t.Fatal(doc)
	}
	manual := models.RestStub{ID: 11, Name: "new", Path: "/b/{id}", Method: "GET", Type: "text", ResponseBody: "other"}
	doc = projectExample(t, doc, manual)
	stub.ResponseBody = "again"
	doc = projectExample(t, doc, stub)
	again, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(again) != 1 || again[0].ResponseBody != "again" || *again[0].OpenAPISourceKey != *stub.OpenAPISourceKey {
		t.Fatal(again, err)
	}
	manual.ResponseBody = "too long"
	if _, err := prototypeDocument(context.Background(), models.OpenAPIContract{Document: doc}, manual); !errors.Is(err, errPrototype) {
		t.Fatal(err)
	}
}

func TestPrototypeSkipsDynamicAndRejectsOversize(t *testing.T) {
	stub := models.RestStub{ID: 7, Path: "/t", Method: "GET", Type: "template", ResponseBody: "{{request.body}}"}
	if got := projectExample(t, emptyPrototype, stub); got != emptyPrototype {
		t.Fatal(got)
	}
	stub.Type = "text"
	stub.ResponseBody = strings.Repeat("x", 2<<20)
	if _, err := prototypeDocument(context.Background(), models.OpenAPIContract{Document: emptyPrototype}, stub); !errors.Is(err, errPrototype) {
		t.Fatal(err)
	}
}

func TestPrototypeOpenAPI31UnionsValidateSavedExamples(t *testing.T) {
	stub := models.RestStub{ID: 1, Name: "item", Method: "GET", Path: "/items", Type: "json", ResponseStatus: 200, ResponseHeaders: `{"Content-Type":"application/json"}`}
	first := `{"value":null,"alt":null,"list":[1,null,{"id":5},true],"nested":{"code":null}}`
	second := `{"value":"available","alt":null,"list":[2.5,{"id":6}],"nested":{"code":"abc"}}`
	doc := strings.Replace(emptyPrototype, "3.0.3", "3.1.0", 1)
	stub.ResponseBody = first
	doc = projectExample(t, doc, stub)
	stub.ID, stub.ResponseBody = 2, second
	doc = projectExample(t, doc, stub)
	if strings.Contains(doc, `"nullable"`) || doc != projectExample(t, doc, stub) {
		t.Fatalf("unexpected or unstable schema: %s", doc)
	}
	var root specObject
	if err := json.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatal(err)
	}
	schema := root
	for _, key := range []string{"paths", stub.Path, "get", "responses", "200", "content", "application/json", "schema", "properties"} {
		schema = specChild(schema, key)
	}
	assertTypes := func(s specObject, want string) {
		t.Helper()
		raw, err := json.Marshal(s["type"])
		if err != nil || string(raw) != want {
			t.Fatalf("%s: want %s in %s", raw, want, doc)
		}
	}
	assertTypes(specChild(schema, "value"), `["null","string"]`)
	assertTypes(specChild(schema, "alt"), `"null"`)
	items := specChild(specChild(schema, "list"), "items")
	assertTypes(items, `["boolean","null","number","object"]`)
	assertTypes(specChild(specChild(items, "properties"), "id"), `"integer"`)
	for body, want := range map[string]int{
		first: 200, second: 200, `{"alt":false}`: 500, `{"value":1}`: 500, `{"nested":{"code":2}}`: 500,
		`{"list":["unexpected"]}`: 500, `{"list":[{"id":false}]}`: 500, `{"list":[2,true,null,{}]}`: 200,
	} {
		store := &widgetStore{doc: doc, revision: 1, validateResponses: true}
		stub.ResponseBody = body
		store.stubs = []models.RestStub{stub}
		service := New(nil, store, store, store, store)
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/items", nil))
		if w.Code != want {
			t.Errorf("%s: got %d %s, want %d", body, w.Code, w.Body.String(), want)
		}
	}
	stub.ResponseBody = first
	updated := projectExample(t, doc, stub)
	if strings.Contains(updated, `"available"`) || strings.Contains(updated, `["null","string"]`) {
		t.Fatal("stale types after edit", updated)
	}
}

func TestPrototypeOpenAPI30UsesNullable(t *testing.T) {
	stub := models.RestStub{ID: 1, Name: "item", Method: "GET", Path: "/items", Type: "json", ResponseStatus: 200, ResponseBody: `{"value":"a"}`}
	doc := projectExample(t, emptyPrototype, stub)
	stub.ID, stub.ResponseBody = 2, `{"value":null}`
	doc = projectExample(t, doc, stub)
	if !strings.Contains(doc, `"nullable":true`) || strings.Contains(doc, `"type":[`) {
		t.Fatal(doc)
	}
}

func TestPrototypeDocumentsParameterNamesWithoutRequestValues(t *testing.T) {
	const original = `openapi: 3.1.0
info: {title: Trips, version: '1'}
paths:
  /trips/{id}:
    parameters:
      - {$ref: '#/components/parameters/Id'}
      - {$ref: '#/components/parameters/Region'}
    get:
      parameters:
        - {$ref: '#/components/parameters/Count'}
      responses:
        404: {description: Missing}
components:
  parameters:
    Id: {in: path, name: id, required: true, schema: {type: integer}}
    Region: {in: header, name: x-region, required: true, schema: {type: string}}
    Count: {in: query, name: limit, schema: {type: integer, minimum: 1}}
`
	private := "private-matcher-value"
	m := models.StringMatcher{EqualTo: &private}
	absent := true
	stub := models.RestStub{ID: 2, Name: "item", Method: "GET", Path: "/trips/{id}", Type: "text", ResponseBody: "ready", ResponseStatus: 200, QueryParams: `{"limit":"1","sort":"private-sort-value"}`,
		RequestConditions: &models.RequestConditions{
			QueryParameters: map[string]models.StringMatcher{"tag": {Includes: []models.StringMatcher{m}}, "sort": m, "omitted": {Absent: &absent}},
			Headers:         map[string]models.StringMatcher{"X-Region": m, "X-Mode": m, "Authorization": m, "Content-Type": m, "Accept": m, "Cookie": m},
			Cookies:         map[string]models.StringMatcher{"tier": m, "Tier": m},
		},
	}
	doc := projectExample(t, original, stub)
	if strings.Contains(doc, "private-") || strings.Contains(doc, "omitted") || doc != projectExample(t, doc, stub) {
		t.Fatal(doc)
	}
	var root specObject
	if err := json.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatal(err)
	}
	op := specChild(specChild(specChild(root, "paths"), stub.Path), "get")
	params := op["parameters"].([]any)
	if len(params) != 6 || params[0].(specObject)["$ref"] != "#/components/parameters/Count" {
		t.Fatal(params)
	}
	got := map[string]bool{}
	for _, raw := range params[1:] {
		p := raw.(specObject)
		if p["required"] != false || specChild(p, "schema")["type"] != "string" {
			t.Fatal(p)
		}
		got[p["in"].(string)+"/"+p["name"].(string)] = true
	}
	w := httptest.NewRecorder()
	renderOpenAPIDocumentation(w, httptest.NewRequest("GET", "/", nil), doc)
	if w.Code != 200 || strings.Contains(w.Body.String(), "private-") {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, key := range []string{"query/tag", "query/sort", "header/X-Mode", "cookie/Tier", "cookie/tier"} {
		if !got[key] || !strings.Contains(w.Body.String(), strings.SplitN(key, "/", 2)[1]) {
			t.Errorf("missing %s in %v or documentation", key, got)
		}
	}
}
