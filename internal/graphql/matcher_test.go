package graphql

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOperationComparison(t *testing.T) {
	const user = "query Find { user(id: 123) { id name } }"
	const variable = "query Find($id: ID = 123) { user(id: $id) { name id } }"
	for _, tc := range []struct {
		name, expected, actual, operation, variables string
		want                                         bool
	}{
		{"selected operation", user + " type User { id: ID }", variable + " query Other { list }", "Find", "{}", true},
		{"variable override", user, variable, "", `{"id":124}`, false},
		{"variable on both sides", variable, variable, "", `{"id":234}`, true},
		{"null default", "{ item(key:null) }", "query($x:ID){ item(key:$x) }", "", "{}", true},
		{"explicit null overrides default", "query Find { user(id:null){id name} }", variable, "", `{"id":null}`, true},
		{"unknown operation", user, user, "Other", "", false},
		{"missing operationName", user, user + " query Other { list }", "", "", false},
		{"different kind", user, "mutation Find { user(id:123){id name} }", "", "", false},
		{"alias matters", user, "query Find { u:user(id:123){id name} }", "", "", false},
		{"nested object literal and variable", "{x(a:{n:[1,null],z:true},b:2)}", "query($f:Input){x(b:2,a:$f)}", "", `{"f":{"z":true,"n":[1,null]}}`, true},
		{"list order", "{x(a:[1,2])}", "{x(a:[2,1])}", "", "", false},
		{"number precision", "{x(a:9007199254740993)}", "query($n:ID){x(a:$n)}", "", `{"n":9007199254740992}`, false},
		{"unused fragment", user + " fragment Extra on User { role }", variable, "", "{}", true},
		{"referenced fragment", "{user {...Fields}} fragment Fields on User{id name}", "{user {...F}} fragment F on User{name id}", "", "", true},
		{"changed fragment", "{user {...Fields}} fragment Fields on User{id name}", "{user {...F}} fragment F on User{name}", "", "", false},
		{"fragment cycle", "{user {...F}} fragment F on User {...F}", "{user {...F}} fragment F on User {...F}", "", "", false},
		{"inline type", "{user {... on User{id}}}", "{user {... on Admin{id}}}", "", "", false},
		{"directive", "{user @skip(if:false)}", "{user @skip(if:true)}", "", "", false},
		{"mutation execution order", "mutation{first second}", "mutation{second first}", "", "", false},
		{"invalid document", user, "query {", "", "", false},
		{"malformed variables", user, user, "", "[]", false},
		{"trailing variables", user, user, "", "{} true", false},
		{"unknown variable", "{x(a:null)}", "{x(a:$missing)}", "", "", false},
		{"enum and string", "{x(a:RED)}", `{x(a:"RED")}`, "", "", false},
		{"escaped string", `{x(a:"a")}`, `{x(a:"\u0061")}`, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, _ := json.Marshal(tc.expected)
			var matcher Matcher
			if err := json.Unmarshal(encoded, &matcher); err != nil {
				t.Fatal(err)
			}
			q := url.Values{"query": {tc.actual}, "operationName": {tc.operation}, "variables": {tc.variables}}
			r := httptest.NewRequest("GET", "/graphql?"+q.Encode(), nil)
			if got := matcher.Matches(ReadRequest(r, nil)); got != tc.want {
				t.Fatalf("match = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestMatcherConfiguration(t *testing.T) {
	for _, source := range []string{"", "{", "type User {id:ID}", strings.Repeat("a", (64<<10)+1)} {
		b, _ := json.Marshal(source)
		var m Matcher
		if json.Unmarshal(b, &m) == nil {
			t.Fatalf("invalid configuration accepted (%d bytes)", len(source))
		}
	}
	var m Matcher
	const rule = `"query Test { id }"`
	if err := json.Unmarshal([]byte(rule), &m); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(m)
	if err != nil || string(b) != rule {
		t.Fatalf("round trip %s %v", b, err)
	}
}
