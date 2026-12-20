package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type mbPredicateCase struct {
	query, body string
	want        int
}

// Exercise CLI preflight, HTTP import, persisted conditions and live routing.
func checkMBPredicate(t *testing.T, rule string, cases []mbPredicateCase) {
	t.Helper()
	doc := `{"protocol":"http","defaultResponse":{"statusCode":404},"stubs":[{"predicates":[` + rule + `],"responses":[{"is":{"statusCode":201}}]}]}`
	data, _, err := PrepareMountebankImport([]byte(doc), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	store := &testStore{}
	if w := importMB(store, string(data), ""); w.Code != 200 || len(store.saved) != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	raw, err := store.saved[0].RequestConditions.Value()
	if err != nil {
		t.Fatal(err)
	}
	var restored models.RequestConditions
	if err = restored.Scan(raw); err != nil {
		t.Fatal(err)
	}
	store.saved[0].RequestConditions = &restored
	store.stubs = store.saved
	service := newTestService(store)
	for _, tc := range cases {
		req := httptest.NewRequest("POST", "/projects/1/items"+tc.query, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != tc.want {
			t.Errorf("%s %q %q: got %d, want %d", rule, tc.query, tc.body, w.Code, tc.want)
		}
	}
}

func rejectMBPredicates(t *testing.T, rules ...string) {
	t.Helper()
	for _, rule := range rules {
		store := &testStore{}
		doc := `{"protocol":"http","stubs":[{"responses":[{"is":{}}]},{"predicates":[` + rule + `],"responses":[{"is":{}}]}]}`
		if w := importMB(store, doc, ""); w.Code != 400 || store.batchCalls != 0 {
			t.Errorf("accepted %s: %d (%d writes)", rule, w.Code, store.batchCalls)
		}
	}
}

func TestMountebankDeepEquals(t *testing.T) {
	checkMBPredicate(t, `{"deepEquals":{"query":{}}}`, []mbPredicateCase{{"", "", 201}, {"?x=", "", 404}})
	checkMBPredicate(t, `{"deepEquals":{"query":{"tag":["red","blue","blue"],"id":42},"method":"post","path":"/items"}}`, []mbPredicateCase{
		{"?ID=42&tag=BLUE&tag=blue&tag=red", "", 201},
		{"?id=42&tag=blue&tag=red", "", 404},
		{"?id=42&tag=red&tag=blue&tag=red", "", 404},
		{"?id=42&tag=red&tag=blue&tag=blue&extra=1", "", 404},
	})
	checkMBPredicate(t, `{"deepEquals":{"form":{"item":"A B"}},"caseSensitive":true}`, []mbPredicateCase{
		{"?other=1", "item=A+B", 201}, {"", "item=a+b", 404}, {"", "ITEM=A+B", 404}, {"", "item=A+B&x=2", 404},
	})
	checkMBPredicate(t, `{"deepEquals":{"body":{"items":[{"id":1},{"id":2}],"active":true}}}`, []mbPredicateCase{
		{"", `{"ACTIVE":true,"items":[{"id":"2"},{"ID":1}]}`, 201},
		{"", `{"active":true,"items":[{"id":2,"more":1},{"id":1}]}`, 404},
		{"", `{"active":true,"items":[{"id":2},{"id":2}]}`, 404},
		{"", "invalid", 404},
	})
	rejectMBPredicates(t, `{"deepEquals":{}}`, `{"deepEquals":{"query":"bad"}}`, `{"deepEquals":{"headers":{"bad key":"v"}}}`, `{"deepEquals":{"unknown":"x"}}`)
}

func TestMountebankExcept(t *testing.T) {
	checkMBPredicate(t, `{"equals":{"body":"AbC","query":{"id":"K-01"}},"except":"-?[0-9]+","comment":"discard runs of digits"}`, []mbPredicateCase{
		{"?id=k-999", "a1b2c3", 201}, {"?id=K-1", "ABd", 404}, {"?id=l-01", "ABC", 404},
	})
	checkMBPredicate(t, `{"equals":{"body":"Harry Potter"},"except":"!$","caseSensitive":true}`, []mbPredicateCase{
		{"", "Harry Potter!", 201}, {"", "harry potter!", 404}, {"", "Harry! Potter", 404},
	})
	checkMBPredicate(t, `{"matches":{"body":"^X[0-9]+$"},"except":"tmp"}`, []mbPredicateCase{
		{"", "TXMP1", 404}, {"", "TMPx123tmp", 201},
	})
	checkMBPredicate(t, `{"deepEquals":{"query":{"value":["a","b"]}},"except":"(foo|bar)"}`, []mbPredicateCase{
		{"?value=barA&value=BFOO", "", 201}, {"?value=barA&value=BFOO&extra=1", "", 404},
	})
	checkMBPredicate(t, `{"exists":{"body":false},"except":"[0-9]"}`, []mbPredicateCase{{"", "123", 201}, {"", "ab", 404}})
	rejectMBPredicates(t, `{"equals":{"body":"x"},"except":"["}`, `{"matches":{"body":"."},"except":1}`, `{"not":{"equals":{"body":"x"}},"except":"x"}`, `{"equals":{"body":"x"},"comment":{"unsupported":true}}`)
}

func TestMountebankNestedJSON(t *testing.T) {
	checkMBPredicate(t, `{"equals":{"body":{"title":"Harry Potter"}},"caseSensitive":true,"comment":"key and value"},
	{"equals":{"body":{"title":"POTTER"}},"except":"HARRY "},
	{"matches":{"body":{"TITLE":"^Harry"}}},
	{"exists":{"body":{"title":true,"name":false}}}`, []mbPredicateCase{
		{"", `{"title":"Harry Potter","other":1}`, 201},
		{"", `{"Title":"Harry Potter"}`, 404},
		{"", `{"title":"Harry Potter","name":"taken"}`, 404},
		{"", "not json", 404},
	})
	checkMBPredicate(t, `{"equals":{"body":{"books":[{"title":"The Hobbit","qty":2},{"title":"Dune"}],"ready":false}}}`, []mbPredicateCase{
		{"", `{"READY":false,"books":[{"title":"dune"},{"title":"THE HOBBIT","qty":"2","extra":1},{}]}`, 201},
		{"", `{"ready":false,"books":[{"title":"dune","qty":2},{"title":"The Hobbit"}]}`, 404},
		{"", `{"ready":false,"books":[{"title":"The Hobbit","qty":2}]}`, 404},
	})
	checkMBPredicate(t, `{"contains":{"body":{"books":{"tags":"war"}}}}`, []mbPredicateCase{
		{"", `{"books":[{"tags":["tea"]},{"tags":["postWar","abc"]}]}`, 201},
		{"", `{"books":[{"tags":["water"]}]}`, 404},
	})
	checkMBPredicate(t, `{"equals":{"query":{"filter":{"mode":"fast"}}}}`, []mbPredicateCase{
		{"?filter=bad&filter=%7B%22mode%22%3A%22FAST%22%7D", "", 201}, {"?filter=fast", "", 404},
	})
	checkMBPredicate(t, `{"equals":{"body":[{"a":1},{"b":true}]}}`, []mbPredicateCase{
		{"", `[{"b":true},{"a":1,"c":2}]`, 201}, {"", `[{"a":2},{"b":true}]`, 404},
	})
	rejectMBPredicates(t, `{"matches":{"body":{"items":[{"id":"["}]}}}`, `{"exists":{"body":{"name":"false"}}}`, `{"equals":{"body":{"x":`+strings.Repeat("[", 20)+`1`+strings.Repeat("]", 20)+`}}}`)
}

func TestMountebankJSONPath(t *testing.T) {
	const books = `{"book":[{"title":"Catcher in the Rye","author":"A","price":10},{"title":"Draft","author":"B","price":3}]}`
	checkMBPredicate(t, `{"equals":{"body":"RYE"},"jsonpath":{"selector":"$..TITLE"},"except":"CATCHER IN THE "},
		{"matches":{"body":"^Catch"},"jsonpath":{"selector":"$..title"},"caseSensitive":true},
		{"exists":{"body":true},"jsonpath":{"selector":"$..author"}},
		{"exists":{"body":false},"jsonpath":{"selector":"$..publisher"}}`, []mbPredicateCase{
		{"", books, 201}, {"", strings.Replace(books, "Catcher", "catcher", 1), 404},
		{"", strings.Replace(books, "price", "publisher", 1), 404}, {"", "not JSON", 404},
	})
	checkMBPredicate(t, `{"deepEquals":{"body":["b","a"]},"jsonpath":{"selector":"$.book[*].author"}},
		{"deepEquals":{"body":"B"},"jsonpath":{"selector":"$.book[1].author"}}`, []mbPredicateCase{
		{"", books, 201}, {"", strings.Replace(books, `"B"`, `"A"`, 1), 404}, {"", `{"book":[{"author":"A"},{"author":"B"},{"author":"C"}]}`, 404},
	})
	checkMBPredicate(t, `{"equals":{"body":"A"},"jsonpath":{"selector":"$.book[?(@.price > 5)].author"}}`, []mbPredicateCase{
		{"", books, 201}, {"", strings.Replace(books, "10", "2", 1), 404},
	})
	checkMBPredicate(t, `{"equals":{"query":{"filter":12}},"jsonpath":{"selector":"$.id"}}`, []mbPredicateCase{
		{"?filter=%7B%22ID%22%3A12%7D", "", 201}, {"?filter=%7B%22ID%22%3A11%7D", "", 404},
	})
	rejectMBPredicates(t, `{"equals":{"body":"x"},"jsonpath":{"selector":"$["}}`, `{"equals":{"body":"x"},"jsonpath":{"selector":"$.x","other":1}}`, `{"equals":{"body":"x"},"jsonpath":null}`, `{"or":[{"equals":{"body":"x"}}],"jsonpath":{"selector":"$.id"}}`)
}

func TestMountebankXPath(t *testing.T) {
	const books = `<books xmlns:s="urn:Books"><title id="1">Harry Potter</title><title id="2">Dune</title><s:summary><![CDATA[Dragons]]></s:summary></books>`
	checkMBPredicate(t, `{"equals":{"body":"POTTER"},"xpath":{"selector":"//TITLE"},"except":"HARRY "},
		{"matches":{"body":"^Harry"},"xpath":{"selector":"//title"},"caseSensitive":true},
		{"contains":{"body":"dragons"},"xpath":{"selector":"//b:summary","ns":{"b":"urn:Books"}}}`, []mbPredicateCase{
		{"", books, 201}, {"", strings.Replace(books, "Harry", "harry", 1), 404},
		{"", strings.Replace(books, "urn:Books", "urn:Music", 1), 404},
	})
	checkMBPredicate(t, `{"deepEquals":{"body":["2","1"]},"xpath":{"selector":"//title/@id"}},
		{"equals":{"body":2},"xpath":{"selector":"count(//title)"}},
		{"equals":{"body":true},"xpath":{"selector":"boolean(//title[@id='2'])"}}`, []mbPredicateCase{
		{"", books, 201}, {"", strings.Replace(books, `id="2"`, `id="3"`, 1), 404},
		{"", strings.Replace(books, "</books>", "<title/></books>", 1), 404},
	})
	checkMBPredicate(t, `{"exists":{"body":false},"xpath":{"selector":"//title/@draft"}}`, []mbPredicateCase{
		{"", books, 201}, {"", `<title draft=""/>`, 404}, {"", "<Title></title>", 404},
		{"", "<!DOCTYPE title><title/>", 404}, {"", "<title/><title/>", 404}, {"", "<b:title/>", 404},
	})
	rejectMBPredicates(t, `{"equals":{"body":"x"},"xpath":{"selector":"//["}}`,
		`{"equals":{"body":"x"},"xpath":{"selector":"//a","ns":null}}`,
		`{"equals":{"body":"x"},"xpath":{"selector":"//a","ns":{"xml":"urn:other"}}}`,
		`{"equals":{"body":"x"},"xpath":{"selector":"//a","extra":1}}`,
		`{"equals":{"body":"x"},"xpath":{"selector":"//a"},"jsonpath":{"selector":"$.a"}}`)
}

func TestMountebankJSONPathExceptFilter(t *testing.T) {
	const order = `{"Lines":[{"Code":"sku-RED","Name":"Red apples"},{"Code":"sku-GREEN","Name":"Green tea"}]}`
	checkMBPredicate(t, `{"equals":{"body":"red apples"},"jsonpath":{"selector":"$.lines[?(@.code == 'RED')].name"},"except":"^SKU-"},
		{"equals":{"body":"sku-RED"},"jsonpath":{"selector":"$.Lines[0].Code"},"caseSensitive":true}`, []mbPredicateCase{
		{"", order, 201}, {"", strings.Replace(order, "sku-RED", "sku-GREEN", 1), 404},
		{"", strings.Replace(order, "Red apples", "Other", 1), 404},
	})
	checkMBPredicate(t, `{"deepEquals":{"body":"Green tea"},"jsonpath":{"selector":"$.Lines[?(@.Code == 'GREEN')].Name"},"caseSensitive":true,"except":"^sku-"}`, []mbPredicateCase{
		{"", order, 201}, {"", strings.Replace(order, "sku-GREEN", "SKU-GREEN", 1), 404},
	})
}

func TestMountebankScalarEquals(t *testing.T) {
	const simple = `{"equals":{"query":{"page":2.0,"available":true,"sku":"01"},"form":{"qty":1e1,"partial":false}}}`
	for _, rule := range []string{simple, `{"or":[{"equals":{"path":"/other"}},` + simple + `]}`} {
		checkMBPredicate(t, rule, []mbPredicateCase{
			{"?page=2&AVAILABLE=TRUE&sku=01", "qty=10&partial=false", 201},
			{"?page=2.0&available=true&sku=01", "qty=10&partial=false", 404},
			{"?page=2&available=true&sku=1", "qty=10&partial=false", 404},
			{"?page=2&available=true&sku=01", "qty=10", 404},
		})
	}
	checkMBPredicate(t, `{"equals":{"body":-0.0,"query":{"v":[1e-6,false]}}}`, []mbPredicateCase{
		{"?v=false&v=0.000001", "0", 201}, {"?v=false", "0", 404}, {"?v=0.000001&v=false", "-0", 404},
	})
	checkMBPredicate(t, `{"equals":{"body":false},"caseSensitive":true}`, []mbPredicateCase{
		{"", "false", 201}, {"", "FALSE", 404}, {"", "", 404},
	})
	rejectMBPredicates(t, `{"equals":{"body":null}}`, `{"equals":{"path":3}}`, `{"equals":{"method":true}}`,
		`{"matches":{"query":{"id":42}}}`, `{"equals":{"headers":{"x-a":[true,null]}}}`)
}
