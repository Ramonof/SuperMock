package models

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestJSONSchemaMatcherDraftsAndRoundTrip(t *testing.T) {
	for _, tc := range []struct{ version, schema, pass, fail string }{
		{"", `{"prefixItems":[{"const":42}],"items":false}`, `[42]`, `[42,43]`},
		{"V202012", `{"$defs":{"item":{"type":"integer","minimum":9007199254740993}},"$ref":"#/$defs/item"}`, "9007199254740993", "9007199254740992"},
		{"V201909", `{"type":"array","contains":{"type":"integer"},"minContains":2}`, `[1,2]`, `[1,"2"]`},
		{"V7", `{"if":{"type":"string"},"then":{"minLength":2},"else":{"type":"null"}}`, `null`, `"a"`},
		{"V6", `{"type":"number","exclusiveMinimum":3}`, "3.1", "3"},
		{"V4", `{"type":"number","minimum":3,"exclusiveMinimum":true}`, "4", "3"},
	} {
		for _, asText := range []bool{true, false} {
			pattern := map[string]any{"matchesJsonSchema": json.RawMessage(tc.schema)}
			if asText {
				pattern["matchesJsonSchema"] = tc.schema
			}
			if tc.version != "" {
				pattern["schemaVersion"] = tc.version
			}
			raw, _ := json.Marshal(pattern)
			var m BodyMatcher
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
			encoded, err := json.Marshal(m)
			if err != nil || string(encoded) != string(raw) {
				t.Fatal(string(raw), string(encoded), err)
			}
			c := RequestConditions{BodyPatterns: []BodyMatcher{m}}
			if !c.MatchesBody([]byte(tc.pass)) || c.MatchesBody([]byte(tc.fail)) {
				t.Fatal(string(raw), tc.pass, tc.fail)
			}
			for _, bad := range []string{"", "{", "null null", tc.pass + " {}", string([]byte{'"', 0xff, '"'})} {
				if c.MatchesBody([]byte(bad)) {
					t.Fatal("accepted malformed input", bad)
				}
			}
		}
	}
}

func TestJSONSchemaMatcherRejectsInvalidAndExternalResources(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write([]byte("{}")) }))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "external.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.ToSlash(path)
	if !strings.HasPrefix(file, "/") {
		file = "/" + file
	}
	for _, ref := range []string{server.URL + "/schema", (&url.URL{Scheme: "file", Path: file}).String(), "other.json", "#/$defs/missing"} {
		raw, _ := json.Marshal(map[string]any{"matchesJsonSchema": map[string]string{"$ref": ref}})
		if err := json.Unmarshal(raw, new(BodyMatcher)); err == nil {
			t.Fatal("accepted external reference", ref)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("requested an external schema")
	}
	for _, bad := range []string{
		`{"matchesJsonSchema":{"type":"something"}}`, `{"matchesJsonSchema":null}`,
		`{"matchesJsonSchema":"{}{}"}`, `{"matchesJsonSchema":{},"schemaVersion":null}`,
		`{"matchesJsonSchema":{},"schemaVersion":"V8"}`, `{"matchesJsonSchema":{},"contains":"x"}`,
		`{"matchesJsonSchema":{"exclusiveMinimum":2},"schemaVersion":"V4"}`,
		`{"matchesJsonSchema":{"$schema":"file:///missing"}}`,
	} {
		if err := json.Unmarshal([]byte(bad), new(BodyMatcher)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestJSONSchemaMatcherSharesExactDocument(t *testing.T) {
	const raw = `{"bodyPatterns":[{"and":[{"matchesJsonSchema":{"properties":{"price":{"minimum":9007199254740993}},"required":["price"]}},{"not":{"equalToJson":{"price":0}}}]},{"matchesJsonPath":{"expression":"$.price","equalToNumber":9007199254740993}}]}`
	var c RequestConditions
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if !c.MatchesBody([]byte(`{"price":9007199254740993}`)) || c.MatchesBody([]byte(`{"price":9007199254740994}`)) {
			t.Fatal("lost exact numeric value")
		}
		c.BodyPatterns[0], c.BodyPatterns[1] = c.BodyPatterns[1], c.BodyPatterns[0]
	}
}
