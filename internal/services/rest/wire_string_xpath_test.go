package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestWireStringXPathRoundTrip(t *testing.T) {
	const input = `{"request":{"method":"POST","urlPath":"/lookup","formParameters":{"doc":{"matchesXPath":{"expression":"/s:item/s:name/text()","equalTo":"tea"},"xPathNamespaces":{"s":"urn:menu"}}}},"response":{"status":200,"body":"hit"}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(input), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(exported)
	if err != nil {
		t.Fatal(err)
	}
	var restored wireMapping
	if err = json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	stub, err = restored.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for doc, status := range map[string]int{`<item xmlns="urn:menu"><name>tea</name></item>`: 200, `<item xmlns="urn:menu"><name>milk</name></item>`: 404, `<item><name>tea</name></item>`: 404, "bad": 404} {
		r := httptest.NewRequest("POST", "/projects/1/lookup", strings.NewReader("doc="+url.QueryEscape(doc)))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != status {
			t.Fatal(doc, w.Code, w.Body.String())
		}
	}
}
