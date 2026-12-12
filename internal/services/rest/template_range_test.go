package rest

import (
	"net/http/httptest"
	"testing"
)

func TestRangeInResponseTemplates(t *testing.T) {
	req := httptest.NewRequest("GET", "/range?from=-2&to=2", nil)
	got, err := RenderMessageTemplate(`{"values":{{range request.query.from.first request.query.to.first}},"joined":"{{arrayJoin ', ' (range 1 5)}}","ids":[{{#each (range 0 (randomInt lower=2 upper=3)) as |id|}}{{id}}{{#unless @last}},{{/unless}}{{/each}}]}`, req, nil)
	if err != nil || string(got) != `{"values":[-2,-1,0,1,2],"joined":"1, 2, 3, 4, 5","ids":[0,1,2]}` {
		t.Fatal(string(got), err)
	}
}

func TestRangeBoundsAndBudget(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{`{{range 2147483647 2147483647}}`: "[2147483647]", `{{range 0 -1}}`: "[]"} {
		got, err := r.render(source, 128)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v", source, got, err)
		}
	}
	for _, source := range []string{`{{range -2147483648 2147483647}}`, `{{range 3 1}}`, `{{range 1 2147483648}}`, `{{range 'one' 3}}`, `{{range 1}}`, `{{range 0 1 2}}`} {
		if got, err := r.render(source, 128); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
}
