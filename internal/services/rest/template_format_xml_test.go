package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestFormatXMLImportedResponse(t *testing.T) {
	stub := models.RestStub{Name: "XML format", Type: "template", Method: "POST", Path: "/xml",
		ResponseBody: `{{formatXml request.body format=request.query.style.first}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	for style, want := range map[string]string{"pretty": "<r>\n  <a>word</a>\n  <b/>\n</r>", "compact": "<r><a>word</a><b/></r>"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/projects/1/xml?style="+style, strings.NewReader(" <r>\n <a\n>word</a> <b /> </r\n>"))
		newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("%s: %d %q", style, w.Code, w.Body.String())
		}
	}
}

func TestFormatXMLBlockAndMixedContent(t *testing.T) {
	for _, src := range []string{
		`<r xmlns:p="urn:items"> before <p:item a="&amp;"/> after </r>`,
		`<r xml:space="preserve"> <b/>  <c/> </r>`,
		`<r> <![CDATA[ ]]><b/> </r>`,
		`<r> <?print data?><!--note--> tail </r>`,
		"<r>  \t\n </r>",
	} {
		for _, style := range []string{"pretty", "compact"} {
			got, err := (&templateRenderer{}).render("{{#formatXml format='"+style+"'}}"+src+"{{/formatXml}}", 512)
			if err != nil || got != src {
				t.Errorf("%s: %q, %v; want %q", style, got, err, src)
			}
		}
	}
	req := httptest.NewRequest("GET", "/?tag=a%26b", nil)
	body, err := RenderMessageTemplate(`{"xml":{{#formatXml}}<r><i>{{request.query.tag.first}}</i></r>{{/formatXml}}}`, req, nil)
	var msg map[string]string
	if err != nil || json.Unmarshal(body, &msg) != nil || msg["xml"] != "<r>\n  <i>a&amp;b</i>\n</r>" {
		t.Fatal(string(body), err)
	}
}

func TestFormatXMLBoundaries(t *testing.T) {
	for _, src := range []string{`{{formatXml}}`, `{{formatXml '<r/>' format='wide'}}`, `{{formatXml '<r><a></r>'}}`, `{{formatXml '<r/><s/>'}}`, `{{formatXml '<p:r/>'}}`, `{{formatXml '<!DOCTYPE r><r/>'}}`} {
		if got, err := (&templateRenderer{}).render(src, 256); err == nil {
			t.Errorf("accepted %s as %q", src, got)
		}
	}
	tmpl := `{{formatXml '<r><a/></r>'}}`
	if got, err := (&templateRenderer{}).render(tmpl, 15); err != nil || got != "<r>\n  <a/>\n</r>" {
		t.Fatal(got, err)
	}
	if _, err := (&templateRenderer{}).render(tmpl, 14); err == nil {
		t.Fatal("ignored output limit")
	}
	if _, err := models.FormatTemplateXML("<r>"+strings.Repeat("<e/>", 32768)+"</r>", false, 1<<20); err == nil {
		t.Fatal("ignored XML tree limit")
	}
}
