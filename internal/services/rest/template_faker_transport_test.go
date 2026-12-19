package rest

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func TestTransportFakerRoundTrip(t *testing.T) {
	n := 0
	for category, fields := range map[string]string{
		"Vehicle":  "make color style vin upholstery driveType fuelType carType engine doors model manufacturer makeAndModel upholsteryColor upholsteryFabric transmission licensePlate",
		"Aviation": "aircraft airport METAR flight airline",
	} {
		for _, field := range strings.Fields(fields) {
			key := category + "." + field
			n++
			value := fakerHTTPValue(t, key)
			if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n") {
				t.Fatal(key, value)
			}
		}
	}
	if n != len(transportFakers) {
		t.Fatal("missing keys", n)
	}
	for _, key := range []string{"Vehicle.carOptions", "Vehicle.standardSpecs"} {
		var values []string
		text := fakerHTTPValue(t, key)
		if err := json.Unmarshal([]byte(text), &values); err != nil || len(values) < 5 || len(values) > 9 {
			t.Fatal(key, text, err)
		}
		seen := map[string]bool{}
		for _, v := range values {
			if v == "" || seen[v] {
				t.Fatal(key, values)
			}
			seen[v] = true
		}
		generate, err := templateFaker(key)
		if err != nil {
			t.Fatal(err)
		}
		data, size := generate()
		if raw, err := json.Marshal(data); err != nil || len(raw) != size {
			t.Fatal(key, size, string(raw), err)
		}
	}
}

func TestTransportFakerFormats(t *testing.T) {
	for _, example := range []string{"1M8GDM9AXKP042788", "1HGCM82633A004352", "1G4AH59H45G118341"} {
		if got := vinCheckDigit([17]byte([]byte(example))); got != example[8] {
			t.Fatalf("%s check digit %c", example, got)
		}
	}
	for key, pattern := range map[string]string{
		"Vehicle.vin":          `^[A-HJ-NPR-Z0-9]{8}[0-9X][A-HJ-NPR-TV-Y1-9][A-HJ-NPR-Z0-9][0-9]{6}$`,
		"Vehicle.licensePlate": `^[A-Z]{3}-[0-9]{4}$`,
		"Vehicle.doors":        `^[2-5]$`,
		"Aviation.flight":      `^[A-Z]{2}[1-9][0-9]{0,3}$`,
		"Aviation.METAR":       `^METAR [A-Z]{4} [0-9]{6}Z [0-9]{5}KT .+ Q[0-9]{4}$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 100 {
			value := transportFakers[key]()
			if !re.MatchString(value) || key == "Vehicle.vin" && vinCheckDigit([17]byte([]byte(value))) != value[8] {
				t.Fatal(key, value)
			}
		}
	}
}
