package rest

import (
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireMockXMLNamesRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		rule, input string
		match       bool
	}{
		{`{"equalToXml":"<thing>Hello</thing>","exemptedComparisons":["NAMESPACE_URI","ELEMENT_TAG_NAME"]}`, `<x:item xmlns:x="urn:test">Hello</x:item>`, true},
		{`{"equalToXml":"<thing>Hello</thing>","exemptedComparisons":["NAMESPACE_URI","ELEMENT_TAG_NAME"]}`, `<item>Goodbye</item>`, false},
		{`{"equalToXml":"<thing>Hello</thing>","exemptedComparisons":["ELEMENT_TAG_NAME"]}`, `<item xmlns="urn:test">Hello</item>`, false},
		{`{"equalToXml":"<thing>Hello</thing>","exemptedComparisons":["NAMESPACE_URI"]}`, `<item>Hello</item>`, false},
		{`{"equalToXml":"<thing xmlns='urn:test'/>","exemptedComparisons":["NAMESPACE_PREFIX"]}`, `<x:thing xmlns:x="urn:test"/>`, true},
		{`{"equalToXml":"<thing xmlns='urn:test'/>","exemptedComparisons":["NAMESPACE_PREFIX"]}`, `<x:thing xmlns:x="urn:other"/>`, false},
		{`{"equalToXml":"<r><a xmlns='urn:z'>1</a><b xmlns='urn:a'>2</b></r>","exemptedComparisons":["NAMESPACE_URI"]}`, `<r><a>1</a><b>2</b></r>`, true},
		{`{"equalToXml":"<r ref='old'/>","exemptedComparisons":["ELEMENT_TAG_NAME"]}`, `<item ref="new"/>`, false},
		{`{"matchesXPath":{"expression":"/root/new","equalToXml":"<old>42</old>","exemptedComparisons":["ELEMENT_TAG_NAME"]}}`, `<root><new>42</new></root>`, true},
	} {
		var mapping wireMapping
		if err := json.Unmarshal([]byte(`{"request":{"method":"POST","url":"/xml","bodyPatterns":[`+tc.rule+`]},"response":{"status":200}}`), &mapping); err != nil {
			t.Fatal(err)
		}
		stub, err := mapping.stub(1)
		if err != nil {
			t.Fatal(tc.rule, err)
		}
		exported, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		stub, err = exported.stub(1)
		if err != nil || stub.RequestConditions.MatchesBody([]byte(tc.input)) != tc.match {
			t.Fatal(tc, err)
		}
	}
}

func TestXMLNameExemptionsDoNotChangeOtherMatchers(t *testing.T) {
	var conditions models.RequestConditions
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"equalToXml":"<original/>","exemptedComparisons":["ELEMENT_TAG_NAME"]},{"equalToXml":"<different/>"}]}`), &conditions); err != nil {
		t.Fatal(err)
	}
	if !conditions.MatchesBody([]byte("<different/>")) || conditions.MatchesBody([]byte("<third/>")) {
		t.Fatal("normalization leaked to another matcher")
	}
}
