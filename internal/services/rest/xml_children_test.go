package rest

import (
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestXMLChildComparisonExemptions(t *testing.T) {
	both := []string{"CHILD_NODELIST_LENGTH", "CHILD_LOOKUP"}
	for _, tc := range []struct {
		expected, actual string
		exempt           []string
		want             bool
	}{
		{"<r><a/></r>", "<r><a/><b/></r>", []string{"CHILD_NODELIST_LENGTH"}, false},
		{"<r><a/></r>", "<r><a/><b/></r>", []string{"CHILD_LOOKUP"}, false},
		{"<r><a/></r>", "<r><a/><b/></r>", both, true},
		{"<r><a/><b/></r>", "<r><a/></r>", both, true},
		{"<r><a>1</a></r>", "<r><a>2</a><b/></r>", both, false},
		{"<r><a/></r>", "<r><b/></r>", both, false},
		{"<r>required</r>", "<r/>", both, true},
		{"<r>text</r>", "<r><a/></r>", []string{"CHILD_LOOKUP"}, true},
		{"<r>text</r>", "<r><a/></r>", []string{"NODE_TYPE"}, false},
		{"<r>text</r>", "<r><![CDATA[text]]></r>", []string{"NODE_TYPE"}, true},
		{"<r>text</r>", "<r><![CDATA[changed]]></r>", []string{"NODE_TYPE"}, false},
		{"<r>one<a/>two</r>", "<r><a/>one<?test extra?>two</r>", both, true},
		{"<r>one<a/>two</r>", "<r><a/>one<?test extra?>other</r>", both, false},
	} {
		data, err := json.Marshal(map[string]any{"bodyPatterns": []any{map[string]any{"equalToXml": tc.expected, "exemptedComparisons": tc.exempt}}})
		if err != nil {
			t.Fatal(err)
		}
		var c models.RequestConditions
		if err = json.Unmarshal(data, &c); err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var restored models.RequestConditions
		if err = json.Unmarshal(out, &restored); err != nil {
			t.Fatal(err)
		}
		if restored.MatchesBody([]byte(tc.actual)) != tc.want {
			t.Error(tc)
		}
	}
}
