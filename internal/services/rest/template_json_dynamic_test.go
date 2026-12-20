package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

var jsonPathExpressionCases = []struct{ source, want string }{
	{`{{val '$.size' assign='path'}}{{jsonPath '{"size":"large"}' path}}`, "large"},
	{`{{jsonPath '{"size":"large"}' (join '$.' 'size' '')}}`, "large"},
	{`{{val '$[1].name' assign='target'}}{{jsonPath '[{"name":"tea"},{"name":"coffee"}]' target}}`, "coffee"},
	{`{{jsonPath '{"size":"large"}' (join '$.' 'missing' '') default='small'}}`, "small"},
}

func TestWireMockJSONPathExpressionReference(t *testing.T) {
	checkWireMockReference(t, jsonPathExpressionCases)
}
func TestJSONPathExpressions(t *testing.T) {
	for _, tc := range jsonPathExpressionCases {
		r := templateRenderer{}
		if got, err := r.render(tc.source, 256); err != nil || got != tc.want {
			t.Errorf("%s: %s %v", tc.source, got, err)
		}
	}
}

func TestJSONPathExpressionInLoop(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: `{"groups":["a","b","c"],"a":[1,2],"b":[],"c":[3]}`}
	source := `{{#each (jsonPath request.body '$.groups') as |name|}}{{val (join '$.' name '') assign='path'}}{{#if (jsonPath request.body path)}}{{name}}={{#each (jsonPath request.body path)}}{{this}}{{/each}}{{else}}empty{{/if}};{{/each}}`
	got, err := r.render(source, 256)
	if err != nil || got != "a=12;empty;c=3;" {
		t.Fatal(got, err)
	}
}

func TestJSONPathExpressionRequestAndTypedOutput(t *testing.T) {
	req := httptest.NewRequest("POST", "/select?field=n", nil)
	req.Header.Set("X-List", "$.rows[*].n")
	got, err := RenderMessageTemplate(`{"ids":{{jsonPath request.body request.headers.X-List}},"exact":{{jsonPath request.body (join '$.rows[0].' request.query.field.first '')}},"fallback":{{jsonPath request.body (join '$.' 'absent' '') default=false}}}`, req, []byte(`{"rows":[{"n":9007199254740993},{"n":3}]}`))
	if err != nil || string(got) != `{"ids":[9007199254740993,3],"exact":9007199254740993,"fallback":false}` {
		t.Fatal(string(got), err)
	}
}

func TestJSONPathExpressionLimits(t *testing.T) {
	for _, input := range []string{"", "missing", "$[", "$." + strings.Repeat("a", 4096), "$" + strings.Repeat(".n", 129)} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Path", input)
		if _, err := RenderMessageTemplate(`{{jsonPath request.body request.headers.X-Path.first default='miss'}}`, req, []byte("{}")); err == nil {
			t.Errorf("accepted path of length %d", len(input))
		}
	}
	for _, source := range []string{`{{jsonPath request.body true}}`, `{{jsonPath request.body 'no-root'}}`, `{{jsonPath request.body '$['}}`, `{{jsonPath request.body unknown}}`, `{{jsonPath request.body}}`} {
		if err := ValidateMessageTemplate(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
	r := templateRenderer{bodyRead: true, body: "{}", steps: 65535}
	if _, err := r.render(`{{jsonPath request.body (join '$.' 'missing' '')}}`, 128); err == nil {
		t.Error("ignored processing budget")
	}
}
