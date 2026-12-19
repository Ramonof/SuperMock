package rest

import (
	"strconv"
	"strings"
	"testing"
)

func TestMeasurementFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, measurementFakers, map[string]string{
		"Measurement": "length height weight volume metricHeight metricLength metricVolume metricWeight",
		"Weather":     "description temperatureCelsius temperatureFahrenheit",
	})
}

func TestMeasurementUnitsAndTemperatures(t *testing.T) {
	for range 100 {
		for field, suffix := range map[string]string{"metricHeight": "meter", "metricLength": "meter", "metricVolume": "liter", "metricWeight": "gram"} {
			if got := measurementFakers["Measurement."+field](); !strings.HasSuffix(got, suffix) {
				t.Fatalf("%s: %q", field, got)
			}
		}
		for unit, upper := range map[string]int{"Celsius": 50, "Fahrenheit": 122} {
			raw := measurementFakers["Weather.temperature"+unit]()
			value, err := strconv.Atoi(raw)
			if err != nil || value < -40 || value > upper {
				t.Fatalf("%s: %q", unit, raw)
			}
		}
	}
}
