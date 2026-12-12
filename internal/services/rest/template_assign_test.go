package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestAssignImportedHeaderAndBody(t *testing.T) {
	stub := models.RestStub{Name: "assign", Method: "GET", Type: "template", Path: "/labels",
		ResponseHeaders: `{"X-Label":"{{#assign 'label'}}order-{{request.query.id.first}}{{/assign}}{{label}}"}`,
		ResponseBody:    `{{#assign 'label'}}{{join 'order' request.query.id.first '-'}}{{/assign}}{{#eq label 'order-42'}}{{label}}/{{label}}{{/eq}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("GET", "/projects/1/labels?id=42", nil))
	if w.Code != 200 || w.Header().Get("X-Label") != "order-42" || w.Body.String() != "order-42/order-42" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestAssignCapturesStringAndRespectsScope(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	got, err := RenderMessageTemplate(`{{#assign 'n'}}{{size 'ab'}}{{/assign}}{"n":{{n}},"same":{{eq n 2}},"items":"{{#each (array 3 4) as |n|}}{{n}}{{/each}}","again":{{n}}}`, req, nil)
	if err != nil || string(got) != `{"n":"2","same":false,"items":"34","again":"2"}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	gotText, err := r.render(`{{#assign 'v'}}one{{/assign}}{{#assign 'v'}}{{v}} two{{/assign}}{{v}}`, 128)
	if gotText != "one two" || err != nil {
		t.Fatal(gotText, err)
	}
	for _, s := range []string{`{{assign 'v'}}`, `{{#assign request.method}}x{{/assign}}`, `{{#assign 'bad.name'}}x{{/assign}}`, `{{#assign 'v'}}x{{/each}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
