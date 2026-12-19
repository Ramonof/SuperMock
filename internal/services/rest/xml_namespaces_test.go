package rest

import (
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestXMLNamespaceAwarenessRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		mode, expected, actual string
		want                   bool
	}{
		{"STRICT", `<a:item xmlns:a="urn:example"/>`, `<b:item xmlns:b="urn:example"/>`, true},
		{"STRICT", "<item/>", "<x:item/>", false},
		{"NONE", "<a:item a:id='1'/>", "<a:item a:id='1'/>", true},
		{"NONE", "<a:item/>", "<b:item/>", false},
		{"NONE", "<item xmlns='one'/>", "<item xmlns='two'/>", false},
		{"NONE", "<item xmlns:a='unused'/>", "<item/>", false},
		{"LEGACY", "<a:item a:id='1'/>", "<b:item a:id='1'/>", true},
		{"LEGACY", "<a:item a:id='1'/>", "<b:item b:id='1'/>", false},
		{"LEGACY", "<a:item xmlns:a='one'/>", "<b:item xmlns:b='two'/>", true},
		{"LEGACY", "<item xmlns='one'/>", "<item xmlns='two'/>", false},
		{"LEGACY", "<a:item/>", "<a:item></b:item>", false},
		{"NONE", "<a:item/>", "<a:item x='1' x='1'/>", false},
	} {
		data, err := json.Marshal(map[string]any{"request": map[string]any{"method": "POST", "url": "/xml", "bodyPatterns": []any{map[string]any{"equalToXml": tc.expected, "namespaceAwareness": tc.mode}}}, "response": map[string]any{"status": 200}})
		if err != nil {
			t.Fatal(err)
		}
		var mapping wireMapping
		if err = json.Unmarshal(data, &mapping); err != nil {
			t.Fatal(tc, err)
		}
		stub, err := mapping.stub(1)
		if err != nil {
			t.Fatal(tc, err)
		}
		exported, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(exported)
		if err != nil {
			t.Fatal(err)
		}
		var restored wireMapping
		if err = json.Unmarshal(out, &restored); err != nil {
			t.Fatal(err)
		}
		stub, err = restored.stub(1)
		if err != nil || stub.RequestConditions.MatchesBody([]byte(tc.actual)) != tc.want {
			t.Fatal(tc, err)
		}
	}
}

func TestXMLRelaxedParsingIsScoped(t *testing.T) {
	var c models.RequestConditions
	for _, pattern := range []string{`{"equalToXml":"<x:item/>","namespaceAwareness":"STRICT"}`, `{"equalToXml":"<x:item/>"}`, `{"equalToXml":"<item/>","namespaceAwareness":"typo"}`} {
		if err := json.Unmarshal([]byte(`{"bodyPatterns":[`+pattern+`]}`), &c); err == nil {
			t.Fatal("unexpectedly accepted", pattern)
		}
	}
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"equalToXml":"<x:item/>","namespaceAwareness":"LEGACY"},{"equalToXml":"<item/>"}]}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.MatchesBody([]byte("<unbound:item/>")) || !c.MatchesBody([]byte("<item/>")) {
		t.Fatal("strict and relaxed XML caches must be independent")
	}
}
