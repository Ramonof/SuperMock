package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type unreadableBody struct{}

func (unreadableBody) Read([]byte) (int, error) { return 0, errors.New("body read failed") }
func (unreadableBody) Close() error             { return nil }

func TestXMLSchemaLocationComparison(t *testing.T) {
	const ns = "http://www.w3.org/2001/XMLSchema-instance"
	document := func(attributes string) string {
		return `<invoice xmlns:s="` + ns + `" xmlns:x="` + ns + `"><line ` + attributes + `/></invoice>`
	}
	for _, tt := range []struct {
		name, expected, actual string
		exempt                 []string
		match                  bool
	}{
		{"prefix alias", `s:schemaLocation="urn:a a.xsd"`, `x:schemaLocation="urn:a a.xsd"`, nil, true},
		{"different schema", `s:schemaLocation="urn:a a.xsd"`, `x:schemaLocation="urn:a b.xsd"`, nil, false},
		{"ordinary attribute exemption is independent", `s:schemaLocation="a"`, `s:schemaLocation="b"`, []string{"ATTR_VALUE"}, false},
		{"different schema allowed", `s:schemaLocation="a"`, `s:schemaLocation="b"`, []string{"SCHEMA_LOCATION"}, true},
		{"required hint missing", `s:noNamespaceSchemaLocation="a"`, "", nil, false},
		{"missing hint exempted", `s:noNamespaceSchemaLocation="a"`, "", []string{"NO_NAMESPACE_SCHEMA_LOCATION"}, true},
		{"unspecified hint", "", `s:noNamespaceSchemaLocation="a"`, nil, true},
		{"wrong exemption", `s:noNamespaceSchemaLocation="a"`, `s:noNamespaceSchemaLocation="b"`, []string{"SCHEMA_LOCATION"}, false},
		{"both exemptions", `s:schemaLocation="a" s:noNamespaceSchemaLocation="b"`, "", []string{"SCHEMA_LOCATION", "NO_NAMESPACE_SCHEMA_LOCATION"}, true},
		{"ordinary name", `schemaLocation="a"`, `schemaLocation="b"`, []string{"SCHEMA_LOCATION"}, false},
		{"other namespace", `xmlns:q="urn:q" q:schemaLocation="a"`, `xmlns:q="urn:q" q:schemaLocation="b"`, []string{"SCHEMA_LOCATION"}, false},
		{"renamed attributes", "id='3'", "ref='4'", []string{"ATTR_NAME_LOOKUP"}, true},
		{"count still compared", "id='3'", "", []string{"ATTR_NAME_LOOKUP"}, false},
		{"lookup still compared", "id='3'", "ref='3'", []string{"ELEMENT_NUM_ATTRIBUTES"}, false},
		{"allow extra attributes", "id='3'", "id='3' ref='4'", []string{"ELEMENT_NUM_ATTRIBUTES", "ATTR_NAME_LOOKUP"}, true},
		{"allow missing attributes", "id='3' ref='4'", "id='3'", []string{"ELEMENT_NUM_ATTRIBUTES", "ATTR_NAME_LOOKUP"}, true},
		{"compare shared values", "id='3' ref='4'", "id='5'", []string{"ELEMENT_NUM_ATTRIBUTES", "ATTR_NAME_LOOKUP"}, false},
		{"schema hints checked independently", "s:schemaLocation='a'", "", []string{"ELEMENT_NUM_ATTRIBUTES", "ATTR_NAME_LOOKUP"}, false},
		{"extra ordinary attribute", "", `s:schemaLocation="a" id="1"`, []string{"SCHEMA_LOCATION"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rule := map[string]any{"equalToXml": document(tt.expected)}
			if tt.exempt != nil {
				rule["exemptedComparisons"] = tt.exempt
			}
			data, err := json.Marshal(map[string]any{"bodyPatterns": []any{rule}})
			if err != nil {
				t.Fatal(err)
			}
			var conditions models.RequestConditions
			if err := json.Unmarshal(data, &conditions); err != nil {
				t.Fatal(err)
			}
			if got := conditions.MatchesBody([]byte(document(tt.actual))); got != tt.match {
				t.Fatalf("match = %v, want %v", got, tt.match)
			}
		})
	}
}

func TestBodySelectionPreservesInputForTheResponse(t *testing.T) {
	fallback := models.RestStub{ID: 1, Name: "fallback", Method: "POST", Path: "/echo", Type: "text", ResponseBody: "default"}
	selected := fallback
	selected.ID, selected.Name, selected.Type, selected.ResponseBody = 2, "echo", "template", "{{{request.body}}}"
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"contains":"marker"},{"matches":"start.*end"}]}`), &selected.RequestConditions); err != nil {
		t.Fatal(err)
	}
	first := selected
	first.RequestConditions = nil
	first.ID, first.Name = 3, "other"
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"contains":"bad"},{"contains":"first"},{"contains":"choice"}]}`), &first.RequestConditions); err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{fallback, first, selected}})
	for _, tc := range []struct{ body, want string }{{"start\nmarker\nend", "start\nmarker\nend"}, {"contains marker", "default"}, {"", "default"}} {
		out := httptest.NewRecorder()
		service.ServeStub(out, httptest.NewRequest("POST", "/projects/1/echo", strings.NewReader(tc.body)))
		if out.Code != 200 || out.Body.String() != tc.want {
			t.Fatalf("input %q: %d %q", tc.body, out.Code, out.Body)
		}
	}
	out := httptest.NewRecorder()
	service.ServeStub(out, httptest.NewRequest("POST", "/projects/1/echo", bytes.NewReader(make([]byte, 1<<20+1))))
	if out.Code != 413 {
		t.Fatalf("oversized input: %d", out.Code)
	}
	request := httptest.NewRequest("POST", "/projects/1/echo", nil)
	request.Body = unreadableBody{}
	out = httptest.NewRecorder()
	service.ServeStub(out, request)
	if out.Code != 400 {
		t.Fatalf("unreadable input: %d", out.Code)
	}
	priority := int32(1)
	fallback.Priority = &priority
	out = httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{selected, fallback}}).ServeStub(out, request)
	if out.Code != 200 || out.Body.String() != "default" {
		t.Fatalf("higher priority route read body: %d %q", out.Code, out.Body)
	}
}

func TestBodyPatternsSurviveMappingAndVariantRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		input   []byte
		match   bool
	}{
		{`{"binaryEqualTo":"AP8="}`, []byte{0, 255}, true},
		{`{"binaryEqualTo":"AP8="}`, []byte{0, 254}, false},
		{`{"binaryEqualTo":""}`, nil, true},
		{`{"absent":true}`, nil, true},
		{`{"equalToXml":"<o id='${xmlunit.ignore}'><name>${xmlunit.ignore}</name></o>","enablePlaceholders":true}`, []byte(`<o><name/></o>`), true},
		{`{"equalToXml":"<o id='${xmlunit.ignore}'><name>${xmlunit.ignore}</name></o>","enablePlaceholders":true}`, []byte(`<o/>`), false},
		{`{"equalToXml":"<o id='${xmlunit.ignore}'/>","enablePlaceholders":true}`, []byte(`<o extra="1"/>`), false},
		{`{"equalToXml":"<o>${xmlunit.ignore}</o>"}`, []byte(`<o>different</o>`), false},
		{`{"equalToXml":"<o amount='[[xmlunit.isNumber]]'>[[xmlunit.matchesRegex(X[0-9]{2})]]</o>","enablePlaceholders":true,"placeholderOpeningDelimiterRegex":"(\\[\\[)","placeholderClosingDelimiterRegex":"]]"}`, []byte(`<o amount="-1.25e3">X42</o>`), true},
		{`{"equalToXml":"<o>${xmlunit.matchesRegex(X[0-9]+)}</o>","enablePlaceholders":true}`, []byte(`<o>X4x</o>`), false},
		{`{"equalToXml":"<o amount='${xmlunit.isNumber}'/>","enablePlaceholders":true}`, []byte(`<o amount="one"/>`), false},
		{`{"matchesXPath":{"expression":"/o/i","equalToXml":"<i>${xmlunit.ignore}</i>","enablePlaceholders":true}}`, []byte(`<o><i>any</i></o>`), true},
		{`{"matchesXPath":"/o/i[@qty > 2]"}`, []byte(`<o><i qty="3"/></o>`), true},
		{`{"matchesXPath":"/o/i[@qty > 2]"}`, []byte(`<o><i qty="1"/></o>`), false},
		{`{"matchesXPath":"//r:id","xPathNamespaces":{"r":"urn:a"}}`, []byte(`<o xmlns="urn:a"><id/></o>`), true},
		{`{"matchesXPath":"//r:id","xPathNamespaces":{"r":"urn:a"}}`, []byte(`<o xmlns:r="urn:b"><r:id/></o>`), false},
		{`{"matchesXPath":{"expression":"//i/text()","equalTo":"B","caseInsensitive":true}}`, []byte(`<o><i>a</i><i>b</i></o>`), true},
		{`{"matchesXPath":{"expression":"/o/@id","matches":"[0-9]{2}"}}`, []byte(`<o id="42"/>`), true},
		{`{"matchesXPath":{"expression":"/o/@id","equalTo":"42"}}`, []byte(`<o n="42"/>`), false},
		{`{"matchesXPath":{"expression":"/o/r:i","equalToXml":"<i xmlns='urn:i'>42</i>"},"xPathNamespaces":{"r":"urn:i"}}`, []byte(`<o xmlns:q="urn:i"><q:i>11</q:i><q:i>42</q:i></o>`), true},
		{`{"matchesXPath":{"expression":"/o/r:i","contains":"xmlns:q=\"urn:i\""},"xPathNamespaces":{"r":"urn:i"}}`, []byte(`<o xmlns:q="urn:i"><q:i>42</q:i></o>`), true},
		{`{"matchesXPath":"//i"}`, []byte(`<i/><i/>`), false},
		{`{"equalToXml":"<o xmlns='urn:orders' id='42'><a/> <b>pay &amp; ship</b></o>"}`, []byte(`<v:o id="42" xmlns:v="urn:orders"><v:b><![CDATA[pay & ship]]></v:b><!-- note --><v:a></v:a></v:o>`), true},
		{`{"equalToXml":"<o xmlns='urn:a'/>"}`, []byte(`<o xmlns="urn:b"/>`), false},
		{`{"equalToXml":"<o xmlns:x='urn:a' x:id='1' order='a'/>"}`, []byte(`<o order="a" xmlns:y="urn:a" y:id="1"/>`), true},
		{`{"equalToXml":"<o><i>1</i><i>2</i></o>"}`, []byte(`<o><i>2</i><i>1</i></o>`), false},
		{`{"equalToXml":"<o><i>1</i><i>2</i></o>","ignoreOrderOfSameNode":true}`, []byte(`<o><i>2</i><i>1</i></o>`), true},
		{`{"equalToXml":"<o><i>1</i><i>2</i></o>","ignoreOrderOfSameNode":true}`, []byte(`<o><i>2</i><i>2</i></o>`), false},
		{`{"equalToXml":"<o><i a='1'>same</i><i a='2'>same</i></o>","ignoreOrderOfSameNode":true}`, []byte(`<o><i a="2">same</i><i a="1">same</i></o>`), false},
		{`{"equalToXml":"<o><i><v>A</v></i><i><v>B</v></i></o>","ignoreOrderOfSameNode":true}`, []byte(`<o><i><v>B</v></i><i><v>A</v></i></o>`), true},
		{`{"equalToXml":"<o><i>start <b/> end</i></o>","ignoreOrderOfSameNode":true}`, []byte(`<o><i>end <b/> start</i></o>`), false},
		{`{"matchesXPath":{"expression":"/doc/o","equalToXml":"<o><i>A</i><i>B</i></o>","ignoreOrderOfSameNode":true}}`, []byte(`<doc><o><i>B</i><i>A</i></o></doc>`), true},
		{`{"and":[{"equalToXml":"<o><i>A</i><i>B</i></o>","ignoreOrderOfSameNode":true},{"not":{"equalToXml":"<o><i>A</i><i>B</i></o>"}}]}`, []byte(`<o><i>B</i><i>A</i></o>`), true},
		{`{"equalToXml":"<o>ready <i/> now</o>"}`, []byte(`<o>now <i/> ready</o>`), false},
		{`{"equalToXml":"<o id='1'/>"}`, []byte(`<o id="1" extra="1"/>`), false},
		{`{"equalToXml":"<o/>"}`, []byte(`<o/><o/>`), false},
		{`{"equalToXml":"<o ref='a'>text</o>","exemptedComparisons":["ATTR_VALUE","TEXT_VALUE"]}`, []byte(`<o ref="b">other</o>`), true},
		{`{"equalToXml":"<o ref='a'>text</o>","exemptedComparisons":["ATTR_VALUE"]}`, []byte(`<o ref="b">other</o>`), false},
		{`{"equalToXml":"<o ref='a'/>","exemptedComparisons":["ATTR_VALUE"]}`, []byte(`<o id="a"/>`), false},
		{`{"equalToXml":"<o>text</o>","exemptedComparisons":["TEXT_VALUE"]}`, []byte(`<o/>`), false},
		{`{"matchesXPath":{"expression":"/root/o","equalToXml":"<o>first</o>","exemptedComparisons":["TEXT_VALUE"]}}`, []byte(`<root><o>second</o></root>`), true},
		{`{"equalToXml":"<?sync first?><o/>","exemptedComparisons":["PROCESSING_INSTRUCTION_DATA"]}`, []byte(`<?sync second?><o/>`), true},
		{`{"equalToXml":"<?sync first?><o/>","exemptedComparisons":["PROCESSING_INSTRUCTION_DATA"]}`, []byte(`<?other first?><o/>`), false},
		{`{"equalToXml":"<?sync first?><o/>","exemptedComparisons":["PROCESSING_INSTRUCTION_TARGET"]}`, []byte(`<?other first?><o/>`), true},
		{`{"equalToXml":"<?sync first?><o/>","exemptedComparisons":["PROCESSING_INSTRUCTION_TARGET"]}`, []byte(`<?other second?><o/>`), false},
		{`{"matchesJsonPath":"$.flags[1]"}`, []byte(`{"flags":[true,false]}`), true},
		{`{"matchesJsonPath":"$['x-y']"}`, []byte(`{"x-y":""}`), true},
		{`{"matchesJsonPath":"$..zip"}`, []byte(`{"addresses":[{"zip":null}]}`), true},
		{`{"matchesJsonPath":"$.items[?(@.qty >= 2)].name"}`, []byte(`{"items":[{"qty":1,"name":"a"},{"qty":2,"name":"b"}]}`), true},
		{`{"matchesJsonPath":"$.items[?(@.qty >= 2)].name"}`, []byte(`{"items":[{"qty":1,"name":"a"},{"qty":2}]}`), false},
		{`{"matchesJsonPath":"$.id"}`, []byte(`{"id":null}`), false},
		{`{"matchesJsonPath":"$.id"}`, []byte(`{"id":[]}`), false},
		{`{"matchesJsonPath":"$"}`, []byte(`{}`), false},
		{`{"matchesJsonPath":"$"}`, []byte(`{"ok":true} trailing`), false},
		{`{"matchesJsonPath":{"expression":"$.sku","equalTo":"ab","caseInsensitive":true}}`, []byte(`{"sku":"AB"}`), true},
		{`{"matchesJsonPath":{"expression":"$.items[?(@.qty>=2)].id","matches":"X[0-9]+"}}`, []byte(`{"items":[{"qty":2,"id":"no"},{"qty":3,"id":"X4"}]}`), true},
		{`{"matchesJsonPath":{"expression":"$.id","equalTo":"9007199254740993"}}`, []byte(`{"id":9007199254740993}`), true},
		{`{"matchesJsonPath":{"expression":"$.enabled","equalTo":"false"}}`, []byte(`{"enabled":false}`), true},
		{`{"matchesJsonPath":{"expression":"$.codes","contains":"ok"}}`, []byte(`{"codes":["no","token-ok"]}`), true},
		{`{"matchesJsonPath":{"expression":"$.codes","contains":"ok"}}`, []byte(`{"codes":["no"]}`), false},
		{`{"matchesJsonPath":{"expression":"$.id","absent":true}}`, []byte(`{"ok":true}`), true},
		{`{"matchesJsonPath":{"expression":"$.id","absent":true}}`, []byte(`{"id":0}`), false},
		{`{"matchesJsonPath":{"expression":"$.id","absent":true}}`, []byte(`bad-json`), false},
		{`{"matchesJsonPath":{"expression":"$..zip","absent":true}}`, []byte(`{"addresses":[]}`), true},
		{`{"matchesJsonPath":{"expression":"$.order","equalToJson":{"items":[1,2]},"ignoreArrayOrder":true}}`, []byte(`{"order":{"items":[2,1]}}`), true},
		{`{"matchesJsonPath":{"expression":"$..qty","equalToJson":[2,3]}}`, []byte(`{"lines":[{"qty":2},{"qty":3}]}`), true},
		{`{"matchesJsonPath":{"expression":"$.order","equalToJson":{"items":[]}}}`, []byte(`{"order":{}}`), false},
		{`{"absent":true}`, []byte(" "), false},
		{`{"equalTo":"data","caseInsensitive":true}`, []byte("DATA"), true},
		{`{"equalToJson":{"a":[100,1.20],"b":null}}`, []byte(`{"b":null, "a":[1e2,12e-1]}`), true},
		{`{"equalToJson":"{\"id\":9007199254740993}"}`, []byte(`{"id":9007199254740992}`), false},
		{`{"equalToJson":"[1,2]"}`, []byte(`[2,1]`), false},
		{`{"equalToJson":{}}`, []byte(`{"extra":null}`), false},
		{`{"equalToJson":{"items":[{"id":"${json-unit.any-number}"}]},"ignoreExtraElements":true}`, []byte(`{"new":false,"items":[{"qty":2,"id":17},{"id":4}]}`), true},
		{`{"equalToJson":{"id":null},"ignoreExtraElements":true}`, []byte(`{"extra":null}`), false},
		{`{"equalToJson":[1,2],"ignoreExtraElements":true}`, []byte(`[1,3,2]`), false},
		{`{"equalToJson":[1,2],"ignoreExtraElements":true}`, []byte(`[1]`), false},
		{`{"equalToJson":[],"ignoreExtraElements":false}`, []byte(`[1]`), false},
		{`{"equalToJson":[{"a":[1,1,2]},null],"ignoreArrayOrder":true}`, []byte(`[null,{"a":[2.0,1,1]}]`), true},
		{`{"equalToJson":[1,1,2],"ignoreArrayOrder":true}`, []byte(`[2,2,1]`), false},
		{`{"equalToJson":[1,2],"ignoreArrayOrder":false}`, []byte(`[2,1]`), false},
		{`{"equalToJson":[1,2],"ignoreArrayOrder":true}`, []byte(`[2,0,1]`), false},
		{`{"equalToJson":[{},{"a":1}],"ignoreArrayOrder":true,"ignoreExtraElements":true}`, []byte(`[{"a":1},{"b":2}]`), true},
		{`{"equalToJson":[{"a":1},{"a":1}],"ignoreArrayOrder":true,"ignoreExtraElements":true}`, []byte(`[{"a":1,"b":2},{"b":1}]`), false},
		{`{"equalToJson":["${json-unit.ignore}","${json-unit.any-number}",2],"ignoreArrayOrder":true}`, []byte(`[1,2,"str"]`), true},
		{`{"equalToJson":"null"}`, []byte(`null`), true},
		{`{"equalToJson":"null"}`, nil, false},
		{`{"equalToJson":"false"}`, []byte("false true"), false},
		{`{"equalToJson":"\"123\""}`, []byte("123"), false},
		{`{"equalToJson":"-0.000e99"}`, []byte("0"), true},
		{`{"equalToJson":"10e99999999999999999999"}`, []byte("1e100000000000000000000"), true},
		{`{"equalToJson":{"id":"${json-unit.any-number}","flags":["${json-unit.any-boolean}"]}}`, []byte(`{"id":2.3,"flags":[false]}`), true},
		{`{"equalToJson":{"id":"${json-unit.any-number}"}}`, []byte(`{"id":"2.3"}`), false},
		{`{"equalToJson":["${json-unit.any-string}"]}`, []byte(`[""]`), true},
		{`{"equalToJson":["${json-unit.any-string}"]}`, []byte(`[null]`), false},
		{`{"equalToJson":["${json-unit.any-boolean}"]}`, []byte(`["false"]`), false},
		{`{"equalToJson":{"optional":"${json-unit.ignore}"}}`, []byte(`{"optional":null}`), true},
		{`{"equalToJson":{"optional":"${json-unit.ignore}"}}`, []byte(`{"other":null}`), false},
		{`{"equalToJson":["#{json-unit.ignore}"]}`, []byte(`[{"a":1}]`), true},
		{`{"equalToJson":["${json-unit.regex}AB|ABC"]}`, []byte(`["ABC"]`), true},
		{`{"equalToJson":["${json-unit.regex}AB|ABC"]}`, []byte(`["ZABC"]`), false},
		{`{"equalToJson":["${json-unit.regex}AB|ABC"]}`, []byte(`["ABCZ"]`), false},
		{`{"equalToJson":["${json-unit.regex}(?i:a|abc)"]}`, []byte(`["ABC"]`), true},
	} {
		var m wireMapping
		if err := json.Unmarshal([]byte(`{"request":{"urlPath":"/x","bodyPatterns":[`+tc.pattern+`]},"response":{"body":"ok"}}`), &m); err != nil {
			t.Fatal(err)
		}
		s, err := m.stub(1)
		if err != nil {
			t.Fatal(err)
		}
		variant, err := json.Marshal(variantFromStub(s))
		if err != nil {
			t.Fatal(err)
		}
		var restored openAPIVariant
		if err := json.Unmarshal(variant, &restored); err != nil {
			t.Fatal(err)
		}
		exported, err := mappingFromStub(restored.stub(1, "/x", "ANY"))
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(exported)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(wire, &m); err != nil {
			t.Fatal(err)
		}
		result, err := m.stub(2)
		if err != nil || result.RequestConditions.Count() != 1 || result.RequestConditions.MatchesBody(tc.input) != tc.match {
			t.Fatalf("pattern %s: %s, %v", tc.pattern, wire, err)
		}
	}
	for _, pattern := range []string{`{"binaryEqualTo":null}`, `{"binaryEqualTo":"??"}`, `{"binaryEqualTo":"AA==","matches":".*"}`, `{"unknown":true}`} {
		var m models.BodyMatcher
		if err := json.Unmarshal([]byte(pattern), &m); err == nil {
			t.Errorf("accepted %s", pattern)
		}
	}
}

func TestInvalidJSONBodyPatterns(t *testing.T) {
	for _, pattern := range []string{
		`{"equalToJson":"not json"}`, `{"equalToJson":"1 2"}`,
		`{"equalToJson":{"id":"${json-unit.regex}["}}`,
		`{"equalToJson":{"id":"${json-unit.regex})(?:"}}`,
		`{"equalToJson":["${json-unit.unknown}"]}`,
		`{"equalToJson":{},"equalTo":"{}"}`,
		`{"equalToJson":{},"ignoreExtraElements":"true"}`,
		`{"equalToJson":{},"ignoreExtraElements":null}`,
		`{"equalToJson":[],"ignoreArrayOrder":"true"}`,
		`{"equalToJson":[],"ignoreArrayOrder":null}`,
		`{"matchesJsonPath":"$.items[?"}`, `{"matchesJsonPath":"items"}`,
		`{"matchesJsonPath":null}`, `{"matchesJsonPath":"$","contains":"a"}`,
		`{"matchesJsonPath":{"contains":"x"}}`, `{"matchesJsonPath":{"expression":4}}`,
		`{"matchesJsonPath":{"expression":"$","unknown":true}}`,
		`{"matchesJsonPath":{"expression":"$","equalTo":"ok","contains":"ok"}}`,
		`{"matchesJsonPath":{"expression":"$","matchesJsonPath":"$"}}`,
		`{"matchesXPath":""}`, `{"matchesXPath":"//p:id"}`, `{"matchesXPath":"//*","xPathNamespaces":{"p":""}}`,
		`{"matchesXPath":{"expression":"//*","unknown":true}}`, `{"matchesXPath":"//*","equalTo":"ok"}`,
		`{"equalToXml":"<a/>","ignoreOrderOfSameNode":"true"}`, `{"equalToXml":"<a><b></a>"}`, `{"equalToXml":"<a id='1' id='2'/>"}`,
		`{"equalToXml":"<a/>","exemptedComparisons":["TYPO"]}`, `{"equalToXml":"<a/>","exemptedComparisons":"ATTR_VALUE"}`,
		`{"equalToXml":"<a xmlns:p='urn:id' xmlns:q='urn:id' p:n='1' q:n='2'/>"}`,
		`{"equalToXml":"<x:o/>"}`, `{"equalToXml":"<!DOCTYPE o><o/>"}`, `{"equalToXml":"tail<o/>"}`,
		`{"equalToXml":"<o/>","enablePlaceholders":"true"}`, `{"equalToXml":"<o/>","enablePlaceholders":true,"placeholderOpeningDelimiterRegex":"["}`,
		`{"equalToXml":"<o>${xmlunit.unknown}</o>","enablePlaceholders":true}`, `{"equalToXml":"<o>${xmlunit.matchesRegex([)}</o>","enablePlaceholders":true}`,
		`{"equalToJson":"1e` + strings.Repeat("9", 1025) + `"}`,
	} {
		var condition models.BodyMatcher
		if err := json.Unmarshal([]byte(pattern), &condition); err == nil {
			t.Errorf("accepted %s", pattern)
		}
	}
}
