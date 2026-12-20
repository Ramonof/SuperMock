package rest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestJSONEachResponse(t *testing.T) {
	const source = `{"items":[{"id":18446744073709551617,"tag":"A&B","children":[false,0,"false"]},{"id":2,"tag":"<tea>","children":[]}],"dict":{"z":2,"a":false,"x.y":3,"z":4}}`
	const rows = `{{#each (jsonPath request.body '$.items') as |row index|}}`
	const entries = `{{#each (jsonPath request.body '$.dict') as |value key|}}`
	for _, tc := range []struct {
		name, template, body, want string
		status                     int
	}{
		{"array", rows + `{{index}}:{{row.id}}/{{tag}}{{#unless @last}};{{/unless}}{{/each}}`, source, "0:18446744073709551617/A&amp;B;1:2/&lt;tea&gt;", 200},
		{"object keys", entries + `{{key}}={{value}}({{@key}});{{/each}}`, source, "z=4(z);a=false(a);x.y=3(x.y);", 200},
		{"nested typed values", rows + `{{#each row.children as |child|}}{{row.id}}={{#if child}}yes{{else}}no{{/if}};{{else}}empty:{{row.id}}{{/each}}{{/each}}`, source, "18446744073709551617=no;18446744073709551617=no;18446744073709551617=yes;empty:2", 200},
		{"nested object", `{{#each (jsonPath request.body '$') as |r|}}{{#each r.dict as |v k|}}{{k}}={{v}};{{/each}}{{r.[odd.key].[0].id}}{{/each}}`, `[{"dict":{"b":2,"a":1},"odd.key":[{"id":42}]}]`, "b=2;a=1;42", 200},
		{"filter and raw", `{{#each (jsonPath request.body '$.items[?(@.id >= 2)].tag')}}{{{this}}} {{/each}}`, `{"items":[{"id":1,"tag":"no"},{"id":2,"tag":"<yes>"}]}`, "<yes> ", 200},
		{"object wildcard order", `{{#each (jsonPath request.body '$.dict.*')}}{{this}};{{/each}}`, source, "4;false;3;", 200},
		{"null and missing", `{{#each (jsonPath request.body '$')}}[{{this.a}}]{{/each}}`, `[null,{"a":"ok"},{}]`, "[][ok][]", 200},
		{"object rendering", `{{#each (jsonPath request.body '$')}}{{{this}}}{{/each}}`, `[{"b":[7],"a":2}]`, `{"a":2,"b":[7]}`, 200},
		{"scalar", entries + `bad{{else}}empty{{/each}}`, `{"dict":false}`, "empty", 200},
		{"invalid", rows + `bad{{else}}{{request.method}}{{/each}}`, "[", "POST", 200},
		{"item limit", rows + `{{/each}}`, `{"items":[` + strings.Repeat("0,", 4096) + `0]}`, "", 500},
		{"input limit", rows + `{{/each}}`, strings.Repeat(" ", (1<<20)+1), "", 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := models.RestStub{Name: "JSON rows", Path: "/rows", Method: "POST", Type: "template", ResponseBody: tc.template, ResponseHeaders: `{"X-Order":"{{#each (jsonPath request.body '$.dict') as |v k|}}{{k}};{{/each}}"}`}
			if err := validateRestStub(s); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/7/rows", strings.NewReader(tc.body)))
			if w.Code != tc.status || (tc.status == 200 && w.Body.String() != tc.want) {
				t.Fatalf("got %d %.250q, want %d %q", w.Code, w.Body.String(), tc.status, tc.want)
			}
			if tc.body == source && w.Header().Get("X-Order") != "z;a;x.y;" {
				t.Fatal(w.Header())
			}
		})
	}
	for _, bad := range []string{rows + `{{row.[unclosed}}{{/each}}`, `{{#each (jsonPath request.body '$') as |v v|}}{{/each}}`, entries + `{{key.no}}{{/each}}`} {
		if _, err := parseRequestTemplate(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestJSONEachContractError(t *testing.T) {
	req, err := http.NewRequest("POST", "http://localhost", strings.NewReader(`{"reasons":["A&B","<C>"]}`))
	if err != nil {
		t.Fatal(err)
	}
	value, err := contractErrorBody(req, "text/plain", 400, errors.New("bad order"), &openapi3.MediaType{Example: `{{#each (jsonPath request.body '$.reasons')}}{{this}}{{#unless @last}},{{/unless}}{{/each}}`}, false)
	if err != nil || string(value) != "A&amp;B,&lt;C&gt;" {
		t.Fatal(string(value), err)
	}
}
