package rest

import (
	"SuperStub/internal/domain/models"
	"net/url"
	"testing"
)

func TestJournalPathTemplateCriteria(t *testing.T) {
	for _, mode := range []string{"urlPathTemplate", "urlPathPattern"} {
		values := url.Values{mode: {"/café/{region}/order-{code}.json"}, "pathParameters": {`{"region":{"equalTo":"A/B"},"code":{"matches":"[0-9]+"}}`}}
		opts, err := parseJournalQuery(values.Encode(), false)
		if err != nil {
			t.Fatal(err)
		}
		for target, want := range map[string]bool{
			"/caf%C3%A9/A%2FB/order-12.json?q=x": true,
			"/caf%C3%A9/A%252FB/order-12.json":   false,
			"/caf%C3%A9/A/B/order-12.json":       false,
			"/caf%C3%A9/A%2FB/order-x.json":      false,
			"/caf%C3%A9/A%2FB/order-12.json/":    false,
			"":                                   false,
		} {
			fields := models.JournalFields{URL: target}
			if fields.Matches(opts.filter.Rules) != want {
				t.Errorf("%s: %s", mode, target)
			}
		}
	}
	for _, values := range []url.Values{
		{"pathParameters": {`{"id":{"absent":true}}`}},
		{"urlPathTemplate": {"/items/{id}"}, "pathParameters": {`{"typo":{"equalTo":"1"}}`}},
		{"urlPathTemplate": {"/items/{id}"}, "urlPathPattern": {".*"}},
		{"urlPathTemplate": {"/items/{id}/{id}"}},
		{"urlPathTemplate": {"/items/{id"}},
		{"urlPathTemplate": {"/items/{id}?"}},
		{"urlPathTemplate": {"/items/{id}"}, "pathParameters": {"{}"}},
	} {
		if _, err := parseJournalQuery(values.Encode(), true); err == nil {
			t.Fatal("unsafe deletion filter accepted", values)
		}
	}
	opts, err := parseJournalQuery("urlPathTemplate=/items/%7Bid%7D", true)
	if err != nil || !(&models.JournalFields{URL: "/items/42"}).Matches(opts.filter.Rules) || (&models.JournalFields{URL: "/items/"}).Matches(opts.filter.Rules) {
		t.Fatal(opts, err)
	}
}
