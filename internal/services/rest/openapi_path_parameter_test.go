package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPathParameterStyleExamples(t *testing.T) {
	for _, tc := range []struct {
		style                 string
		explode               bool
		scalar, array, object string
	}{
		{"simple", false, "blue", "blue,black", "B,150,R,100"},
		{"simple", true, "blue", "blue,black", "B=150,R=100"},
		{"label", false, ".blue", ".blue,black", ".B,150,R,100"},
		{"label", true, ".blue", ".blue.black", ".B=150.R=100"},
		{"matrix", false, ";color=blue", ";color=blue,black", ";color=B,150,R,100"},
		{"matrix", true, ";color=blue", ";color=blue;color=black", ";B=150;R=100"},
	} {
		for raw, want := range map[string]string{`"blue"`: tc.scalar, `["blue","black"]`: tc.array, `{"R":100,"B":150}`: tc.object} {
			p := importParameter{Name: "color", Style: tc.style, Explode: &tc.explode}
			got, err := serializePathParameter(&p, json.RawMessage(raw))
			if got != want || err != nil {
				t.Errorf("%s explode=%v %s: got %q, %v, want %q", tc.style, tc.explode, raw, got, err, want)
			}
		}
	}
}

const pathStyleContract = `openapi: 3.0.3
paths:
  /things/{id}/{tail}:
    parameters:
      - {name: id, in: path, required: true, style: matrix, explode: true}
      - {name: tail, in: path, required: true, example: end}
      - {name: tag, in: query, required: true, example: free}
    get:
      responses:
        '200':
          content:
            text/plain:
              examples:
                items:
                  x-parameter-values: {id: ['a/b', 'a;b', 'é', ''], tag: ok}
                  value: list
                object:
                  x-parameter-values: {id: {'x=y': 'q,z', 'y': '{data}'}, tag: ok}
                  value: record
`

func TestImportedPathCollectionsRouteAndRoundTrip(t *testing.T) {
	for _, generate := range []bool{false, true} {
		store, status := importExampleDocumentWithQuery(t, pathStyleContract, fmt.Sprintf("?generateParameters=%t", generate))
		if status != 200 || len(store.saved) != 2 {
			t.Fatalf("generate=%v: status %d, saved %v", generate, status, store.saved)
		}
		restored := make([]models.RestStub, 0, len(store.saved))
		for _, stub := range store.saved {
			m, err := mappingFromStub(stub)
			if err != nil {
				t.Fatal(err)
			}
			round, err := m.stub(1)
			if err != nil {
				t.Fatal(err)
			}
			restored = append(restored, round)
		}
		tail := "/else"
		if generate {
			tail = "/end"
		}
		for _, list := range [][]models.RestStub{store.saved, restored} {
			store.stubs = list
			for _, tc := range []struct{ path, body string }{
				{"/;id=a%2fb;id=a%3bb;id=%C3%A9;id" + tail + "?tag=ok", "list"},
				{"/;x%3Dy=q%2Cz;y=%7Bdata%7D" + tail + "?tag=ok&extra=yes", "record"},
				{"/;x%3Dy=q,z;y=%7Bdata%7D" + tail + "?tag=ok", ""},
				{"/;id=a/b;id=a%3Bb;id=%C3%A9;id" + tail + "?tag=ok", ""},
				{"/;id=a%2Fb;id=a%3Bb;id=%C3%A9;id" + tail + "?tag=bad", ""},
			} {
				w := httptest.NewRecorder()
				newTestService(store).ServeStub(w, httptest.NewRequest("GET", "/projects/1/things"+tc.path, nil))
				if tc.body == "" && w.Code != 404 || tc.body != "" && (w.Code != 200 || w.Body.String() != tc.body) {
					t.Errorf("generate=%v %s: %d %q", generate, tc.path, w.Code, w.Body.String())
				}
			}
		}
	}
}

func TestPathCollectionsRejectInvalidImports(t *testing.T) {
	for _, sub := range [][2]string{
		{"style: matrix", "style: form"},
		{"['a/b', 'a;b', 'é', '']", "[]"},
		{"['a/b', 'a;b', 'é', '']", "[null]"},
		{"['a/b', 'a;b', 'é', '']", "{outer: {nested: true}}"},
		{"{'x=y': 'q,z', 'y': '{data}'}", "['a/b', 'a;b', 'é', '']"},
		{"['a/b', 'a;b', 'é', '']", "['" + strings.Repeat("%", 23000) + "']"},
	} {
		store, status := importExampleDocument(t, strings.Replace(pathStyleContract, sub[0], sub[1], 1))
		if status != 400 || store.batchCalls != 0 {
			t.Fatalf("replace %s: %d, %d writes", sub[0], status, store.batchCalls)
		}
	}
}
