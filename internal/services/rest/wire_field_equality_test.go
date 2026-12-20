package rest

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"

	"SuperStub/internal/domain/models"
)

// Exercise the mapping converter, stored request conditions and live handler.
func checkWireFieldEquality(t *testing.T, rule string, values map[string]int) {
	t.Helper()
	var original wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/lookup","queryParameters":{"filter":`+rule+`}},"response":{"status":200,"body":"hit"}}`), &original); err != nil {
		t.Fatal(err)
	}
	stub, err := original.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := stub.RequestConditions.Value()
	if err != nil {
		t.Fatal(err)
	}
	stub.RequestConditions = &models.RequestConditions{}
	if err = stub.RequestConditions.Scan(raw); err != nil {
		t.Fatal(err)
	}
	out, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var imported wireMapping
	if err = json.Unmarshal(data, &imported); err != nil {
		t.Fatal(err)
	}
	stub, err = imported.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for value, want := range values {
		path := "/projects/1/lookup"
		if value != "<missing>" {
			path += "?filter=" + url.QueryEscape(value)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%q: status %d want %d, mapping %s", value, w.Code, want, data)
		}
	}
}

func TestWireFieldEqualToJSON(t *testing.T) {
	checkWireFieldEquality(t, `{"equalToJson":{"id":9007199254740993,"tags":["a","b"],"qty":"${json-unit.any-number}"},"ignoreExtraElements":true,"ignoreArrayOrder":true}`, map[string]int{
		`{"qty":2.1,"extra":true,"tags":["b","a"],"id":9007199254740993}`: 200,
		`{"qty":2.1,"tags":["a","b"],"id":9007199254740992}`:              404,
		`{"qty":"2","tags":["a","b"],"id":9007199254740993}`:              404,
		"bad JSON": 404, "<missing>": 404,
	})
	checkWireFieldEquality(t, `{"or":[{"equalToJson":"{\"k\":1}"},{"equalTo":"empty"}]}`, map[string]int{`{ "k": 1.0 }`: 200, `{"k":1,"a":2}`: 404, "empty": 200, "<missing>": 404})
	for _, rule := range []string{`{"equalToJson":"bad"}`, `{"equalToJson":{},"equalTo":"x"}`, `{"equalToJson":[],"ignoreArrayOrder":"yes"}`, `{"ignoreExtraElements":true}`} {
		var m models.StringMatcher
		if json.Unmarshal([]byte(rule), &m) == nil {
			t.Errorf("accepted %s", rule)
		}
	}
}

func TestWireFieldEqualToXML(t *testing.T) {
	checkWireFieldEquality(t, `{"equalToXml":"<order id='${xmlunit.ignore}'><i>1</i><i>2</i></order>","enablePlaceholders":true,"ignoreOrderOfSameNode":true}`, map[string]int{
		`<order id="abc"><i>2</i><i>1</i></order>`: 200,
		`<order id="42"><i>1</i><i>1</i></order>`:  404,
		`<order id="42"><i>1</i></order>`:          404,
		"not XML":                                  404, "<missing>": 404,
	})
	checkWireFieldEquality(t, `{"and":[{"matchesXPath":"//book"},{"equalToXml":"<book lang='en' id='7'/>"}]}`, map[string]int{
		`<book id="7" lang="en"></book>`: 200, `<book lang="fr" id="7"/>`: 404,
	})
	for _, rule := range []string{`{"equalToXml":"<bad>"}`, `{"equalToXml":"<x/>","equalTo":"x"}`, `{"equalToXml":"<x/>","namespaceAwareness":"bad"}`, `{"enablePlaceholders":true}`} {
		var m models.StringMatcher
		if json.Unmarshal([]byte(rule), &m) == nil {
			t.Errorf("accepted %s", rule)
		}
	}
}

func TestWireFieldBinaryEqualTo(t *testing.T) {
	checkWireFieldEquality(t, `{"binaryEqualTo":"AP9B"}`, map[string]int{
		"\x00\xffA": 200, "\x00\xfeA": 404, "AP9B": 404, "\x00\xff": 404, "<missing>": 404,
	})
	checkWireFieldEquality(t, `{"binaryEqualTo":""}`, map[string]int{"": 200, "<missing>": 404, "a": 404})
	for _, rule := range []string{`{"binaryEqualTo":"@bad"}`, `{"binaryEqualTo":"YQ==","equalTo":"a"}`, `{"binaryEqualTo":null}`, `{"binaryEqualTo":"YQ==","ignoreExtraElements":true}`} {
		var m models.StringMatcher
		if json.Unmarshal([]byte(rule), &m) == nil {
			t.Errorf("accepted %s", rule)
		}
	}
}
