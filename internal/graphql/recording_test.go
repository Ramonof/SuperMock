package graphql

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRecordingKeepsOnlyReachableFragments(t *testing.T) {
	const source = `query Other($tag:String!){ item { ...Private ...Shared } }
 query Selected { item { ... on Item { ...Details } ...Shared } }
 fragment Private on Item { secret(tag:$tag) }
 fragment Shared on Item { id }
 fragment Details on Item { name ...Shared ...Nested }
 fragment Nested on Item { price }`
	schema, err := CompileSchema(`type Query{item: Item} type Item{id: ID! name: String price: Int secret(tag:String!):String}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			r := httptest.NewRequest(method, "/graphql?operationName=Selected&query="+url.QueryEscape(source), nil)
			body, _ := json.Marshal(map[string]string{"query": source, "operationName": "Selected"})
			if _, err := Prepare(schema, r, body); err != nil {
				t.Fatalf("invalid input: %v", err)
			}
			recorded := RecordingQuery(r, body)
			if strings.Contains(recorded, "Private") || strings.Contains(recorded, "secret") || strings.Contains(recorded, "Other") || strings.Count(recorded, "fragment Shared") != 1 || !strings.Contains(recorded, "Nested") {
				t.Fatalf("unexpected fragments in %q", recorded)
			}
			replay, _ := json.Marshal(map[string]string{"query": recorded})
			if _, err := Prepare(schema, httptest.NewRequest("POST", "/", nil), replay); err != nil {
				t.Fatalf("recording is not executable: %v", err)
			}
			matcher, err := NewMatcher(recorded)
			if err != nil || !matcher.Matches(ReadRequest(r, body)) {
				t.Fatal("recording doesn't match original operation", err)
			}
		})
	}
}

func TestRecordingRejectsAmbiguousOrBrokenReferences(t *testing.T) {
	for _, source := range []string{
		`query A { one } query A { two }`,
		`query A { ...Missing }`,
		`query A { ...F } fragment F on Query { one } fragment F on Query { two }`,
		`query A { ...F } fragment F on Query { ...F }`,
	} {
		body, _ := json.Marshal(map[string]string{"query": source, "operationName": "A"})
		if got := RecordingQuery(httptest.NewRequest("POST", "/", nil), body); got != "" {
			t.Errorf("recorded %s", got)
		}
	}
}
