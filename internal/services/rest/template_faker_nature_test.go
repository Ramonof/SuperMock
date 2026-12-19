package rest

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestFakerNatureWireMockRoundTrip(t *testing.T) {
	count := 0
	for category, fields := range map[string]string{
		"Animal":  "name species genus scientificName",
		"Cat":     "name breed registry",
		"Horse":   "name breed",
		"Science": "element unit scientist tool quark leptons bosons elementSymbol",
		"Space":   "planet moon galaxy nebula star agency meteorite company starCluster constellation agencyAbbreviation nasaSpaceCraft distanceMeasurement",
	} {
		for _, field := range strings.Fields(fields) {
			key := category + "." + field
			count++
			value := fakerHTTPValue(t, key)
			if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n") {
				t.Errorf("%s produced %q", key, value)
			}
		}
	}
	if len(natureFakers) != count {
		t.Fatalf("expected %d keys, have %d", count, len(natureFakers))
	}
}

func TestNatureFakerFormats(t *testing.T) {
	for key, pattern := range map[string]string{
		"Animal.species":           `^[a-z]+$`,
		"Animal.genus":             `^[A-Z][a-z]+$`,
		"Animal.scientificName":    `^[A-Z][a-z]+ [a-z]+$`,
		"Science.elementSymbol":    `^[A-Z][a-z]?$`,
		"Science.quark":            `^(up|down|charm|strange|top|bottom)$`,
		"Space.agencyAbbreviation": `^[A-Z]{3,5}$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 100 {
			value := natureFakers[key]()
			if !re.MatchString(value) || key == "Animal.scientificName" && !slices.Contains(animalNames, value) {
				t.Fatalf("%s produced %q", key, value)
			}
		}
	}
}
