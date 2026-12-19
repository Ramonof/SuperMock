package rest

import (
	"context"
	"encoding/json"
	"errors"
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
