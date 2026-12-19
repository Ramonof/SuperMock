package rest

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestFakerCommerceMappingsAndJSON(t *testing.T) {
	for category, names := range map[string]string{
		"Job": "position field seniority keySkills title", "Marketing": "buzzwords", "Money": "currency currencyCode",
		"Company":      "name bs suffix url industry profession buzzword logo catchPhrase",
		"Commerce":     "brand department material vendor price productName promotionCode",
		"Subscription": "plans statuses paymentMethods subscriptionTerms paymentTerms",
		"Color":        "name hex", "Size": "adjective", "GarmentSize": "size",
	} {
		for _, name := range strings.Fields(names) {
			key := category + "." + name
			got := fakerHTTPValue(t, key)
			if strings.TrimSpace(got) == "" {
				t.Error(key)
			}
			pattern := map[string]string{
				"Company.url":            `^https://[^/ ]+\.[^/ ]+$`,
				"Company.logo":           `^https://example\.org/logos/[a-f0-9-]+\.png$`,
				"Commerce.price":         `^\d+\.\d{2}$`,
				"Commerce.promotionCode": `^[A-Z]{6}[0-9]{4}$`,
				"Color.hex":              `^#[0-9a-f]{6}$`,
			}[key]
			if pattern != "" && !regexp.MustCompile(pattern).MatchString(got) {
				t.Errorf("%s: %q", key, got)
			}
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	result, err := RenderMessageTemplate(`{"price":{{random 'Commerce.price'}},"product":{{random 'Commerce.productName'}}}`, req, nil)
	var item struct{ Price, Product string }
	if err != nil || json.Unmarshal(result, &item) != nil || item.Product == "" || item.Price == "" {
		t.Fatal(string(result), err)
	}
}
