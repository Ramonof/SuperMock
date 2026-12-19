package rest

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFakerFoodWireMockRoundTrip(t *testing.T) {
	for category, fields := range map[string]string{
		"Food":       "ingredient spice dish fruit vegetable sushi measurement",
		"Coffee":     "descriptor name1 name2 body country region variety notes blendName intensifier",
		"Beer":       "name style hop yeast malt",
		"Dessert":    "variety topping flavor",
		"Restaurant": "name type description namePrefix nameSuffix review",
	} {
		for _, field := range strings.Fields(fields) {
			key := category + "." + field
			value := fakerHTTPValue(t, key)
			if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n") || !utf8.ValidString(value) {
				t.Errorf("%s produced %q", key, value)
			}
		}
	}
}

func TestFakerCompoundFoodNames(t *testing.T) {
	for _, key := range []string{"Restaurant.name", "Coffee.blendName"} {
		for range 100 {
			if name := foodFakers[key](); len(strings.Fields(name)) != 2 {
				t.Fatalf("%s produced %q", key, name)
			}
		}
	}
}
