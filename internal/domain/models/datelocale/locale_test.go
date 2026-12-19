package datelocale_test

import (
	_ "embed"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/domain/models/datelocale"
)

//go:embed locales.tsv
var data string

func TestDateLocaleStyles(t *testing.T) {
	day := time.Date(2024, 2, 29, 23, 5, 0, 0, time.UTC)
	seen := map[string]bool{}
	for _, row := range strings.Split(strings.TrimSpace(data), "\n") {
		ids, _, _ := strings.Cut(row, "\t")
		var profile *datelocale.Locale
		for _, id := range strings.Fields(ids) {
			l, err := datelocale.Lookup(id)
			if err != nil || seen[id] || profile != nil && profile != l {
				t.Fatal(id, err)
			}
			seen[id] = true
			profile = l
		}
		for _, date := range []string{"full", "long", "medium", "short"} {
			for _, clock := range []string{"", "full", "long", "medium", "short"} {
				pattern := profile.Pattern(date, clock)
				if v, err := models.FormatTemplateDateLocale(day, pattern, profile); err != nil || v == "" {
					t.Fatal(ids, pattern, err)
				}
			}
		}
	}
	if len(seen) < 1000 {
		t.Fatalf("only %d tags", len(seen))
	}
}
