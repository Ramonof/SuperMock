package rest

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

// Exercise the JSON helpers documented at https://docs.wiremock.io/response-templating/json
// through both server rendering and replay of the exported WireMock mapping.
func TestCloudJSONOperations(t *testing.T) {
	for _, tc := range []struct{ name, body, source, want string }{
		{"object iteration", `{"labels":{"z":3,"a":1}}`,
			`{{#each (jsonPath request.body '$.labels') as |value key|}}{{{key}}}={{{value}}}{{/each}}`, `z=3a=1`},
		{"bounded flattened history", `[{"id":1},{"id":2}]`,
			`{{#jsonArrayAdd request.body flatten=true maxItems=3}}[{"id":3},{"id":4}]{{/jsonArrayAdd}}`, `[{"id":2},{"id":3},{"id":4}]`},
		{"missing array", `{}`, `{{#jsonArrayAdd (val existingArray or='[]')}}{"id":7}{{/jsonArrayAdd}}`, `[{"id":7}]`},
		{"add to one nested list", `[{"names":["a"]},{"names":[]}]`,
			`{{#assign 'item'}}"b"{{/assign}}{{jsonArrayAdd request.body item jsonPath='$[0].names'}}`, `[{"names":["a","b"]},{"names":[]}]`},
		{"filtered removal", `[{"id":1},{"id":2},{"id":1}]`,
			`{{jsonRemove request.body '$.[?(@.id == 1)]'}}`, `[{"id":2}]`},
		{"nested merge", `{"row":{"a":0,"b":false},"list":[1,2]}`,
			`{{#jsonMerge request.body removeNulls=true}}{"row":{"a":null,"c":"d"},"list":[3]}{{/jsonMerge}}`, `{"row":{"b":false,"c":"d"},"list":[3]}`},
		{"nested stable sort", `[{"rows":[{"id":0},{"rank":2,"id":3},{"rank":2,"id":1},{"rank":3},{"rank":null}]},{"rows":[]}]`,
			`{{jsonSort request.body '$[0].rows[*].rank' order='desc' nulls='last'}}`,
			`[{"rows":[{"rank":3},{"rank":2,"id":3},{"rank":2,"id":1},{"id":0},{"rank":null}]},{"rows":[]}]`},
		{"sorted filtered result", `[{"id":3},{"id":2},{"id":1}]`,
			`{{jsonSort (jsonRemove request.body '$.[?(@.id == 2)]') '$[*].id'}}`, `[{"id":1},{"id":3}]`},
		{"typed values", `{"ids":[9007199254740993,false,null]}`,
			`{{parseJson request.body 'input'}}{{toJson input.ids}}`, `[9007199254740993,false,null]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := models.RestStub{ID: 1, ProjectId: 1, Name: tc.name, Method: "POST", Path: "/transform", Type: "template", ResponseStatus: 200, ResponseBody: tc.source}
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
			var replay string
			for _, target := range []string{"/transform", "/projects/1/transform"} {
				req := httptest.NewRequest("POST", target, strings.NewReader(tc.body))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				if target == "/transform" {
					runner.ServeHTTP(w, req)
					replay = w.Body.String()
				} else {
					service.ServeStub(w, req)
				}
				if w.Body.String() != replay {
					t.Errorf("server and replay disagree: %q vs %q", w.Body.String(), replay)
				}
				if w.Code != 200 || !reflect.DeepEqual(cloudJSONValue(w.Body.String()), cloudJSONValue(tc.want)) {
					t.Errorf("%s got %d %q, want %q", target, w.Code, w.Body.String(), tc.want)
				}
			}
		})
	}
}

// Whitespace and object key order are not significant in JSON. Preserve array
// order and exact number literals, and compare plain text byte for byte.
func cloudJSONValue(s string) any {
	if !json.Valid([]byte(s)) {
		return []byte(s)
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return []byte(s)
	}
	return v
}
