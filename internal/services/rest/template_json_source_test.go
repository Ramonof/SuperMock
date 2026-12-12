package rest

import (
	"net/http/httptest"
	"testing"
)

func TestJSONPathOnHeaderVariableAndSubexpression(t *testing.T) {
	req := httptest.NewRequest("POST", "/pick", nil)
	req.Header.Set("X-Items", `{"items":[{"id":9007199254740993,"on":true},{"id":2,"on":false}]}`)
	got, err := RenderMessageTemplate(`{{parseJson request.headers.X-Items 'doc'}}{"enabled":{{jsonPath doc '$.items[?(@.on == true)].id'}},"second":{{jsonPath request.headers.X-Items '$.items[1].id'}},"single":{{jsonPath (parseJson '[false]') '$[0]'}},"missing":{{jsonPath doc '$.missing[*]'}}}`, req, []byte("not used"))
	if err != nil || string(got) != `{"enabled":[9007199254740993],"second":2,"single":false,"missing":[]}` {
		t.Fatal(string(got), err)
	}
}

func TestJSONPathSourceReevaluatedInsideLoops(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: `[{"on":true,"v":[1,2]},{"on":false,"v":[3]},{"on":true,"v":[4]}]`}
	source := `{{#each (jsonPath request.body '$') as |row|}}{{val row assign='current'}}{{#if (jsonPath current '$.on')}}+{{else}}-{{/if}}{{#each (jsonPath row '$.v[*]')}}{{this}}{{/each}};{{/each}}`
	got, err := r.render(source, 256)
	if err != nil || got != "+12;-3;+4;" {
		t.Fatal(got, err)
	}
	r = templateRenderer{}
	got, err = r.render(`{{jsonPath '{"k":"header-only"}' '$.k'}}`, 128)
	if err != nil || got != "header-only" {
		t.Fatal(got, err)
	}
	if ValidateMessageTemplate(`{{xPath (parseJson '[]') '//item'}}`) == nil {
		t.Fatal("changed XML path grammar")
	}
}
