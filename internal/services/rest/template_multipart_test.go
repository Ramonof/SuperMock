package rest

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestMultipartTemplateWithMatchedParts(t *testing.T) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, part := range []struct {
		name, media string
		data        []byte
	}{
		{"note", "text/plain; charset=iso-8859-1", []byte("caf\xe9")},
		{"invoice.bin", "application/octet-stream", []byte{0, 255, 1}},
	} {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+part.name+`"`)
		h.Set("Content-Type", part.media)
		h["X-Tags"] = []string{"first", "second"}
		out, err := form.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = out.Write(part.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	stub := models.RestStub{Name: "Upload", Path: "/upload", Method: "POST", Type: "template",
		ResponseBody:    `{{request.multipart}}|{{#each request.parts as |part name|}}{{name}}={{#if part.binary}}{{part.bodyAsBase64}}{{else}}{{part.body}}{{/if}}:{{part.headers.content-type}};{{/each}}|{{request.parts.note.headers.x-tags.[-2]}}/{{request.parts.note.headers.[X-Tags].last}}/{{request.parts.note.headers.X-Tags.[2]}}|{{#if request.parts.note.binary}}wrong{{else}}text{{/if}}`,
		ResponseHeaders: `{"X-Data":"{{request.parts.[invoice.bin].bodyAsBase64}}"}`}
	if err := json.Unmarshal([]byte(`{"multipartPatterns":[{"name":"invoice.bin","bodyPatterns":[{"binaryEqualTo":"AP8B"}]}]}`), &stub.RequestConditions); err != nil {
		t.Fatal(err)
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Data") != "AP8B" || w.Body.String() != "true|note=café:text/plain; charset=iso-8859-1;invoice.bin=AP8B:application/octet-stream;|first/second/|text" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestMultipartFieldsAreLazyAndTyped(t *testing.T) {
	const flag = `{"flag":{{request.multipart}},"label":"{{#if request.multipart}}parts{{else}}plain{{/if}}"}`
	for _, tc := range []struct{ media, want string }{
		{"text/plain", `{"flag":false,"label":"plain"}`}, {"multipart/mixed; boundary=a", `{"flag":true,"label":"parts"}`},
	} {
		req := httptest.NewRequest("POST", "/", nil)
		req.Header.Set("Content-Type", tc.media)
		got, err := RenderMessageTemplate(flag, req, nil)
		if err != nil || string(got) != tc.want {
			t.Fatal(tc, string(got), err)
		}
		r := templateRenderer{request: newRequestMetadata(req, "/"), readBody: func() ([]byte, error) { t.Fatal("flag read the body"); return nil, nil }}
		if _, err = r.render(`{{request.multipart}}`, 100); err != nil {
			t.Fatal(err)
		}
		if tc.media == "text/plain" {
			got, err := r.render(`{{request.parts.nope.body}}{{#each request.parts}}bad{{else}}empty{{/each}}`, 100)
			if err != nil || got != "empty" {
				t.Fatal(got, err)
			}
		}
	}
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=a")
	r := templateRenderer{request: newRequestMetadata(req, "/"), bodyRead: true, body: "--a\r\nContent-Disposition: form-data; name=x\r\n\r\npartial\r\n--a\r\nbroken"}
	if got, err := r.render(`{{request.parts.x.body}}`, 100); err != nil || got != "" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"request.parts.", "request.parts.x.other", "request.parts.x.body.first", "request.parts.x.headers.X.bad"} {
		if ValidateMessageTemplate("{{"+bad+"}}") == nil {
			t.Fatal(bad)
		}
	}
}

func TestMultipartStateOperationUsesPart(t *testing.T) {
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"path":"/file","name":"store","method":"POST","type":"template","response_body":"{{state 'stored'}}","request_conditions":{"stateOperations":[{"operation":"SET","key":"stored","value":"{{request.parts.file.bodyAsBase64}}"}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}
	svc := New(nil, store, store, store, store)
	req := httptest.NewRequest("POST", "/projects/1/file", strings.NewReader("--a\r\nContent-Disposition: form-data; name=file\r\n\r\nab\r\n--a--\r\n"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=a")
	w := httptest.NewRecorder()
	svc.ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "YWI=" {
		t.Fatal(w.Code, w.Body.String())
	}
}
