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

const soapRequest = `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" xmlns:m="urn:orders"><s:Header><m:id>secret</m:id></s:Header><s:Body><m:order ref="42"><m:id>A&amp;B</m:id></m:order></s:Body></s:Envelope>`

func TestXMLResponseTemplates(t *testing.T) {
	for _, tc := range []struct {
		name, template, body, want string
		status                     int
	}{
		{"text", `{{xPath request.body '/doc/id/text()'}}`, "<doc><id>A&amp;B</id></doc>", "A&amp;B", 200},
		{"attribute", `{{{xPath request.body '/doc/id[@type="}}"]/@key'}}}`, `<doc><id type="}}" key="123"/></doc>`, "123", 200},
		{"subdocument", `{{{xPath request.body '/doc/t:id'}}}`, `<doc xmlns:t="urn:test"><t:id>ok</t:id></doc>`, `<t:id xmlns:t="urn:test">ok</t:id>`, 200},
		{"SOAP 1.1", `{{soapXPath request.body '/order/id/text()'}} {{soapXPath request.body '/order/@ref'}}`, soapRequest, "A&amp;B 42", 200},
		{"SOAP 1.2", `{{{soapXPath request.body '//id/text()'}}}`, strings.ReplaceAll(soapRequest, "http://schemas.xmlsoap.org/soap/envelope/", "http://www.w3.org/2003/05/soap-envelope"), "A&B", 200},
		{"SOAP subtree", `{{{soapXPath request.body '/order/id'}}}`, soapRequest, `<m:id xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" xmlns:m="urn:orders">A&amp;B</m:id>`, 200},
		{"isolated body", `{{soapXPath request.body '//Header | /order/../../Header'}}`, soapRequest, "", 200},
		{"not SOAP", `{{soapXPath request.body '//id/text()'}}`, "<Envelope><Body><id>bad</id></Body></Envelope>", "", 200},
		{"no match", `{{xPath request.body '//unavailable'}}`, soapRequest, "", 200},
		{"malformed", `{{xPath request.body '//id'}}`, "<doc><id>bad</doc>", "", 200},
		{"DTD", `{{xPath request.body '//id'}}`, "<!DOCTYPE id><id>bad</id>", "", 200},
		{"multiple", `{{xPath request.body '//id/text()'}}`, "<doc><id>a</id><id>b</id></doc>", "a", 200},
		{"response limit", strings.Repeat(`{{xPath request.body '/id/text()'}}`, 5), "<id>" + strings.Repeat("a", (1<<20)-16) + "</id>", "", 500},
		{"request limit", `{{xPath request.body '//id'}}`, strings.Repeat("a", 1<<20+1), "", 413},
		{"header newline", `ok`, "<doc ref='a&#10;b'/>", "", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := models.RestStub{Name: "XML template", Path: "/orders", Method: "POST", Type: "template", ResponseBody: tc.template,
				ResponseHeaders: `{"X-Reference":"{{xPath request.body '//@ref'}}"}`}
			if err := validateRestStub(s); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/7/orders", strings.NewReader(tc.body)))
			if w.Code != tc.status || (w.Code == 200 && w.Body.String() != tc.want) {
				t.Fatalf("got %d %q, want %d %q", w.Code, w.Body.String(), tc.status, tc.want)
			}
			if tc.body == soapRequest && w.Header().Get("X-Reference") != "42" {
				t.Fatal(w.Header())
			}
		})
	}
	for _, invalid := range []string{`{{xPath request.body '//['}}`, `{{soapXPath request.path '/id'}}`, `{{xPath request.body '/id' extra}}`} {
		if _, err := parseRequestTemplate(invalid); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}

func TestXMLContractErrorTemplate(t *testing.T) {
	req, err := http.NewRequest("POST", "http://localhost/orders", strings.NewReader(soapRequest))
	if err != nil {
		t.Fatal(err)
	}
	body, err := contractErrorBody(req, "text/plain", 400, errors.New("invalid order"), &openapi3.MediaType{Example: `{{soapXPath request.body '/order/id/text()'}} {{xPath request.body '//*[@ref!="}}"]/@ref'}}`}, false)
	if err != nil || string(body) != "A&amp;B 42" {
		t.Fatal(string(body), err)
	}
}
