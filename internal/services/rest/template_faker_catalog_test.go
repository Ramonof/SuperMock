package rest

import (
	_ "embed"
	"strings"
	"testing"
	"unicode/utf8"
)

//go:embed testdata/faker-keys.txt
var fakerCloudKeys string

// The fixture is the unique list of keys in the WireMock Cloud random-faker
// reference, independent of the production maps and Datafaker extraction.
func TestFakerCloudCatalog(t *testing.T) {
	keys := make(map[string]bool)
	categories := make(map[string]bool)
	for _, key := range strings.Fields(fakerCloudKeys) {
		category, _, ok := strings.Cut(key, ".")
		if !ok || keys[key] {
			t.Fatalf("invalid or duplicate Faker key: %s", key)
		}
		keys[key] = true
		categories[category] = true
		t.Run(key, func(t *testing.T) {
			value := fakerHTTPValue(t, key)
			if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || strings.Contains(value, "{{random ") {
				t.Errorf("invalid response from %s", key)
			}
		})
	}
	if len(keys) != 910 || len(categories) != 189 {
		t.Fatalf("catalog has %d keys in %d categories", len(keys), len(categories))
	}
}
