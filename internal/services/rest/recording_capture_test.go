package rest

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func mustRecordingRules(t *testing.T, request string) *RecordingRules {
	t.Helper()
	rules, err := CompileRecordingRules([]byte(`[{"template":{"request":` + request + `}}]`))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestRecordingBodyCapture(t *testing.T) {
	const pattern = `{"bodyPatterns":[{"matchesJsonPath":{"expression":"$.ref","equalTo":"{{ recordedValue }}","caseInsensitive":true}}]}`
	for _, bad := range []string{strings.Replace(pattern, "$.ref", "$.ref[*]", 1), `{"bodyPatterns":[{"equalToJson":"\"{{recordedValue}}\""}]}`, `{"bodyPatterns":[{"matches":"{{recordedValue}}"}]}`} {
		if _, err := CompileRecordingRules([]byte(`[{"template":{"request":` + bad + `}}]`)); err == nil {
			t.Error(bad)
		}
	}
	rules := mustRecordingRules(t, pattern)
	for i := range 16 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			value := fmt.Sprintf("X-%d", i)
			raw := []byte(`{"ref":"` + value + `","private":"skip-me"}`)
			r := httptest.NewRequest("POST", "/orders", nil)
			m := wireMapping{Request: &wireRequest{Method: "POST", URL: "/orders"}, Response: &wireResponse{Status: 200}}
			ok, err := rules.transform(&m, r, requestTarget{path: "/orders", full: "/orders"}, raw)
			got, _ := json.Marshal(m.Request)
			if !ok || err != nil || !strings.Contains(string(got), `"equalTo":"`+value+`"`) || !strings.Contains(string(got), `"caseInsensitive":true`) || strings.Contains(string(got), "skip-me") {
				t.Fatal(string(got), ok, err)
			}
		})
	}
}

func TestRecordingBodyImport(t *testing.T) {
	rules := mustRecordingRules(t, `{"bodyPatterns":[{"matchesJsonPath":{"expression":"$.id","equalTo":"{{recordedValue}}"}}]}`)
	for source, want := range map[string]bool{`{"equalToJson":"{\"id\":7,\"other\":4}"}`: true, `{"equalTo":"{\"id\":7}"}`: true, `{"matchesJsonPath":"$.id"}`: false, `{"equalToJson":"{}"}`: false} {
		mappings, err := ReadImportFile([]byte(`{"mappings":[{"request":{"url":"/a","method":"POST","bodyPatterns":[` + source + `]},"response":{"status":200}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		err = mappings.Transform(rules)
		if (err == nil) != want {
			t.Error(source, err)
			continue
		}
		if !want {
			continue
		}
		got, _ := json.Marshal(mappings)
		if !strings.Contains(string(got), `"equalTo":"7"`) || strings.Contains(string(got), "other") {
			t.Fatal(string(got))
		}
	}
}

func TestRecordingFormImport(t *testing.T) {
	rules := mustRecordingRules(t, `{"formParameters":{"account":{"equalTo":"{{recordedValue}}"}}}`)
	for source, want := range map[string]bool{
		`"formParameters":{"account":{"equalTo":"a+b"}}`: true,
		`"formParameters":{"account":{"matches":".*"}}`:  false,
		`"headers":{"Content-Type":{"equalTo":"application/x-www-form-urlencoded"}},"bodyPatterns":[{"equalTo":"account=a%2Bb"}]`: true,
		`"bodyPatterns":[{"equalTo":"account=a%2Bb"}]`: false,
	} {
		mappings, err := ReadImportFile([]byte(`{"mappings":[{"request":{"url":"/a?account=other","method":"POST",` + source + `},"response":{"status":200}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		err = mappings.Transform(rules)
		if (err == nil) != want {
			t.Error(source, err)
			continue
		}
		if want {
			got := mappings[0].Request.FormParameters["account"].EqualTo
			if got == nil || *got != "a+b" {
				t.Fatal(source, got)
			}
		}
	}
}

func TestRecordingPathImport(t *testing.T) {
	rules := mustRecordingRules(t, `{"urlPathTemplate":"/accounts/{region}/order-{ref}","pathParameters":{"region":{"equalTo":"{{recordedValue}}"},"ref":{"equalTo":"{{recordedValue}}"}}}`)
	for source, want := range map[string]string{
		`"url":"/accounts/eu%2Fus/order-a%2Bb?ref=other"`:    "eu/us",
		`"urlPath":"/accounts/north/order-a+b"`:              "north",
		`"urlPathTemplate":"/accounts/{region}/order-{ref}"`: "",
		`"urlPattern":"/accounts/.*"`:                        "",
		`"url":"/accounts/eu/us/order-a%2Bb"`:                "",
	} {
		mappings, err := ReadImportFile([]byte(`{"mappings":[{"request":{"method":"GET",` + source + `},"response":{"status":200}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		err = mappings.Transform(rules)
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "recordedValue") {
				t.Fatal(source, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		req := mappings[0].Request
		if req.URL != "" || req.Path != "" || *req.PathParameters["region"].EqualTo != want || *req.PathParameters["ref"].EqualTo != "a+b" {
			t.Error(source, req)
		}
	}
}

func TestRecordingXPathImport(t *testing.T) {
	rules := mustRecordingRules(t, `{"bodyPatterns":[{"matchesXPath":{"expression":"/order/id/text()","equalTo":"{{recordedValue}}"}}],"headers":{"X-Context":{"matchesXPath":{"expression":"/p:o/@team","equalTo":"{{recordedValue}}"},"xPathNamespaces":{"p":"urn:team"}}}}`)
	data := `{"mappings":[{"request":{"method":"POST","url":"/a","bodyPatterns":[{"equalToXml":"<order><id>7</id><secret>private</secret></order>"}],"headers":{"x-context":{"equalTo":"<o xmlns='urn:team' team='A' other='private'/>"}}},"response":{"status":200}}]}`
	mappings, err := ReadImportFile([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err = mappings.Transform(rules); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(mappings)
	for _, want := range []string{`"equalTo":"7"`, `"equalTo":"A"`, `"xPathNamespaces":{"p":"urn:team"}`} {
		if !strings.Contains(string(got), want) || strings.Contains(string(got), "private") {
			t.Fatal(string(got))
		}
	}
	if _, err = mappings[0].stub(1); err != nil {
		t.Fatal(err)
	}
}
