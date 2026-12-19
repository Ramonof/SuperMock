package rest

import (
	"regexp"
	"testing"

	"golang.org/x/text/language"
)

func TestGeographyFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, geographyFakers, map[string]string{
		"Country":        "name flag currency currencyCode capital countryCode2 countryCode3",
		"Nation":         "flag language isoCountry nationality capitalCity isoLanguage",
		"Compass":        "word azimuth abbreviation",
		"Mountain":       "name range",
		"Mountaineering": "mountaineer",
		"Australia":      "locations animals states",
	})
}

func TestGeographyFakerFormats(t *testing.T) {
	for key, pattern := range map[string]string{
		"Country.flag":         `^[\x{1F1E6}-\x{1F1FF}]{2}$`,
		"Nation.flag":          `^[\x{1F1E6}-\x{1F1FF}]{2}$`,
		"Country.countryCode2": `^[A-Z]{2}$`,
		"Country.countryCode3": `^[A-Z]{3}$`,
		"Nation.isoCountry":    `^[A-Z]{2}$`,
		"Nation.isoLanguage":   `^[a-z]{2}$`,
		"Compass.abbreviation": `^([NS][EW]?|[EW])$`,
		"Compass.azimuth":      `^(0|45|90|135|180|225|270|315)$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 200 {
			if got := geographyFakers[key](); !re.MatchString(got) {
				t.Fatalf("%s generated %q", key, got)
			}
		}
	}
	for range 200 {
		region := fakerCountryRegion()
		if r, err := language.ParseRegion(region.ISO3()); err != nil || r != region {
			t.Fatal(region, region.ISO3(), r, err)
		}
	}
}
