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
