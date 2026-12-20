package rest

import (
	"regexp"
	"strings"
	"testing"
)

func TestDroneFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, droneFakers, map[string]string{"Drone": "weight flightTime maxSpeed maxAscentSpeed maxDescentSpeed maxAltitude maxFlightDistance maxWindResistance maxAngularVelocity maxTiltAngle operatingTemperature batteryCapacity batteryVoltage batteryWeight chargingTemperature maxChargingPower maxResolution"})
	for fields, pattern := range map[string]string{
		"weight batteryWeight":                     "[0-9]{3} g",
		"maxAltitude maxFlightDistance":            "[0-9]{4} m",
		"maxAscentSpeed maxDescentSpeed":           "[0-9] m/s",
		"maxSpeed":                                 "[0-9]{2} m/s",
		"flightTime":                               "[0-9]{2} min",
		"batteryCapacity":                          "[23][0-9]{3} mAh",
		"batteryVoltage":                           "[0-9]{2}[.][0-9]V",
		"maxWindResistance":                        "[0-9]{2}[.][0-9] m/s",
		"operatingTemperature chargingTemperature": "[0-9]{2}°-[0-9]{3}°F",
		"maxChargingPower":                         "[0-9]{2}W",
		"maxResolution":                            "[0-9]{2}MP",
		"maxAngularVelocity":                       "[0-9]{2}°/s",
		"maxTiltAngle":                             "[0-9]{2}°",
	} {
		re := regexp.MustCompile("^" + pattern + "$")
		for _, field := range strings.Fields(fields) {
			for range 20 {
				if s := droneFakers["Drone."+field](); !re.MatchString(s) {
					t.Fatalf("%s generated %q", field, s)
				}
			}
		}
	}
}
