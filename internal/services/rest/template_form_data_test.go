package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestFormDataFromImportedRESTMapping(t *testing.T) {
	stub := models.RestStub{Name: "form", Type: "template", Method: "POST", Path: "/submit",
		ResponseBody: `{{formData request.body 'form' urlDecode=true}}{{form.title}}|{{form.tag}}|{{form.tag.first}}|{{form.tag.1}}|{{form.tag.last}}|{{#each form.tag as |v|}}{{v}}{{#unless @last}}/{{/unless}}{{/each}}|{{#if form.missing}}bad{{else}}ok{{/if}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/submit", strings.NewReader("title=caf%C3%A9+menu&tag=a&tag=b%2Bc&tag=z"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "café menu|a|a|b+c|z|a/b+c/z|ok" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestFormDataInJSONAndScopes(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{formData request.body 'f'}}{"raw":{{f}},"decoded":{{formData request.body urlDecode=true encoding='ISO-8859-1'}},"second":{{f.tag.[1]}},"single":{{f.word.first}},"absent":{{f.tag.9}}}`, req, []byte("word=caf%E9&tag=x&tag=y&flag&empty="))
	want := `{"raw":{"tag":["x","y"],"word":"caf%E9"},"decoded":{"tag":["x","y"],"word":"café"},"second":"y","single":"caf%E9","absent":null}`
	if err != nil || string(got) != want {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for _, source := range []string{`{{formData}}`, `{{formData 'x=y' 'bad.name'}}`, `{{formData 'x=%XX' urlDecode=true}}`} {
		if got, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
	source := `{{#if (eq request.method 'POST')}}{{formData 'x=one' 'f'}}{{/if}}{{f.x}}`
	r.request = newRequestMetadata(req, "/")
	if got, err := r.render(source, 256); got != "one" || err != nil {
		t.Fatal(got, err)
	}
	r.request = newRequestMetadata(httptest.NewRequest("GET", "/", nil), "/")
	if got, err := r.render(source, 256); got != "" || err != nil {
		t.Fatal("form leaked across templates", got, err)
	}
}

func TestNestedFormData(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	data := []byte("name=Alice+Brown&metadata%5Border_id%5D=abc%3D42&metadata[city]=M%C3%BCnchen&address[office][zip]=00001&tags[]=a&tags[]=b&flag=&p=x=y")
	got, err := RenderMessageTemplate(`{{formData request.body 'f' urlDecode=true nested=true}}{"meta":{{f.metadata}},"name":{{f.name}},"id":{{f.metadata.order_id}},"zip":{{f.address.office.zip}},"tag":{{f.tags.last}},"empty":{{f.flag}},"p":{{f.p}}}`, req, data)
	if err != nil || string(got) != `{"meta":{"city":"München","order_id":"abc=42"},"name":"Alice Brown","id":"abc=42","zip":"00001","tag":"b","empty":"","p":"x=y"}` {
		t.Fatal(string(got), err)
	}
	for _, tc := range []struct{ input, want string }{
		{"a[b]=A&a[b]=B", `{"a":{"b":["A","B"]}}`},
		{"a[]=single", `{"a":["single"]}`},
		{"a[999999999]=one", `{"a":{"999999999":"one"}}`},
	} {
		got, err := RenderMessageTemplate(`{{formData request.body nested=true}}`, req, []byte(tc.input))
		if err != nil || string(got) != tc.want {
			t.Error(tc.input, string(got), err)
		}
	}
	got, err = RenderMessageTemplate(`{{formData request.body urlDecode=true}}`, req, []byte("meta%5Bid%5D=1&empty="))
	if err != nil || string(got) != `{"meta%5Bid%5D":"1"}` {
		t.Fatal(string(got), err)
	}
}

func TestNestedFormDataRejectsAmbiguousPaths(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	for _, body := range []string{"a=1&a[b]=2", "a[b]=2&a=1", "a[]=1&a[b]=2", "a[b=x", "a]b[c]=x", "a[][x]=1", "a[x]suffix=1", "[b]=1", "a%xy=1", "a" + strings.Repeat("[b]", 17) + "=1"} {
		if _, err := RenderMessageTemplate(`{{formData request.body nested=true urlDecode=true}}`, req, []byte(body)); err == nil {
			t.Error(body)
		}
	}
	if err := ValidateMessageTemplate(`{{formData request.body nested='oops'}}`); err == nil {
		t.Fatal("invalid boolean")
	}
}
