package rest

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const collectionQueryAPI = `openapi: 3.0.3
paths:
  /search:
    get:
      parameters:
        - {name: id, in: query, required: true, schema: {type: array, items: {type: integer}, default: [2, 1, 1]}}
        - {name: filter, in: query, required: true, style: deepObject, explode: true, example: {active: true, color: "r&b"}}
        - {name: words, in: query, required: true, style: spaceDelimited, explode: false, example: [tea, coffee]}
        - {name: location, in: query, required: true, style: pipeDelimited, explode: false, example: {x: 1, y: 2}}
        - {name: list, in: query, required: true, style: form, explode: false, example: [1, 2]}
        - {name: label, in: query, required: true, style: form, explode: true, example: {lang: en, unit: km}}
      responses:
        '200': {content: {text/plain: {example: found}}}
`

func TestOpenAPICollectionQueryReachesGeneratedStub(t *testing.T) {
	store, code := importExampleDocumentWithQuery(t, collectionQueryAPI, "?generateParameters=true")
	if code != 200 || len(store.saved) != 1 {
		t.Fatal(code, store.saved)
	}
	store.stubs = store.saved
	svc := newTestService(store)
	values := url.Values{"id": {"1", "2", "1"}, "filter[active]": {"true"}, "filter[color]": {"r&b"},
		"words": {"tea coffee"}, "location": {"x|1|y|2"}, "list": {"1,2"}, "lang": {"en"}, "unit": {"km"}}
	for _, tc := range []struct {
		ids  []string
		want int
	}{{[]string{"1", "2", "1"}, 200}, {[]string{"2", "1"}, 404}, {[]string{"1", "2", "1", "3"}, 404}} {
		values["id"] = tc.ids
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("GET", "/projects/1/search?"+values.Encode(), nil))
		if w.Code != tc.want || w.Code == 200 && w.Body.String() != "found" {
			t.Fatal(w.Code, w.Body.String(), values)
		}
	}
}

func TestOpenAPICollectionQueryRejectsAmbiguousExamplesBeforeSaving(t *testing.T) {
	for _, source := range []string{
		strings.Replace(collectionQueryAPI, "{lang: en, unit: km}", "{id: 7}", 1),
		strings.Replace(collectionQueryAPI, "{active: true, color: \"r&b\"}", "{inner: [one, two]}", 1),
		strings.Replace(collectionQueryAPI, "style: deepObject, explode: true", "style: deepObject, explode: false", 1),
		strings.Replace(collectionQueryAPI, "style: pipeDelimited, explode: false", "style: pipeDelimited, explode: true", 1),
	} {
		store, code := importExampleDocumentWithQuery(t, source, "?generateParameters=true")
		if code != 400 || store.batchCalls != 0 {
			t.Fatal(code, store.saved)
		}
	}
}

func TestOpenAPIRepeatedQueryOrderCannotDistinguishExamples(t *testing.T) {
	source := strings.Replace(parameterizedExamples, "id: 'x y', view: short", "id: 'x y', view: [ab, xy]", 1)
	source = strings.Replace(source, "id: 'x y', view: complete", "id: 'x y', view: [xy, ab]", 1)
	store, status := importExampleDocument(t, source)
	if status != 400 || store.batchCalls != 0 {
		t.Fatal(status, store.saved)
	}
}
