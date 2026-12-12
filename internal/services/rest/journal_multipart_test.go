package rest

import (
	"net/url"
	"testing"
)

func TestParseJournalMultipartPatterns(t *testing.T) {
	for _, remove := range []bool{false, true} {
		for _, value := range []string{`{}`, `[]`, `null`, `[null]`, `[{"matchingType":"NONE"}]`, `[{"unknown":"field"}]`} {
			if _, err := parseJournalQuery("multipartPatterns="+url.QueryEscape(value), remove); err == nil {
				t.Fatalf("accepted %s", value)
			}
		}
		options, err := parseJournalQuery("multipartPatterns="+url.QueryEscape(`[{"matchingType":"ALL","headers":{"Content-Type":{"contains":"text"}}}]`), remove)
		if err != nil || len(options.filter.Rules.MultipartPatterns) != 1 || options.filter.Rules.MultipartPatterns[0].MatchingType != "ALL" {
			t.Fatal(options, err)
		}
	}
}
