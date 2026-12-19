package rest

import (
	"regexp"
	"testing"
)

func TestHardwareFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, hardwareFakers, map[string]string{
		"Device":               "platform modelName serial manufacturer",
		"ElectricalComponents": "active passive electromechanical",
		"House":                "room furniture",
		"Appliance":            "brand equipment",
		"Construction":         "materials roles trades heavyEquipment subcontractCategories standardCostCodes",
	})
}

func TestHardwareFakerIdentifiers(t *testing.T) {
	for field, pattern := range map[string]string{"Device.serial": `^[A-Z]{3}[0-9]{9}$`, "Construction.standardCostCodes": `^(0[1-9]|1[0-6])-[0-9]{3}$`} {
		check := regexp.MustCompile(pattern)
		for range 100 {
			if got := hardwareFakers[field](); !check.MatchString(got) {
				t.Fatalf("%s: %q", field, got)
			}
		}
	}
}
