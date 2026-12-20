package rest

import "github.com/brianvoe/gofakeit/v7"

func fakerDigits(pattern string) func() string {
	return func() string { return gofakeit.Numerify(pattern) }
}

var droneFakers = map[string]func() string{
	"Drone.weight":               fakerDigits("### g"),
	"Drone.flightTime":           fakerDigits("## min"),
	"Drone.maxSpeed":             fakerDigits("## m/s"),
	"Drone.maxAscentSpeed":       fakerDigits("# m/s"),
	"Drone.maxDescentSpeed":      fakerDigits("# m/s"),
	"Drone.maxAltitude":          fakerDigits("#### m"),
	"Drone.maxFlightDistance":    fakerDigits("#### m"),
	"Drone.maxWindResistance":    fakerDigits("##.# m/s"),
	"Drone.maxAngularVelocity":   fakerDigits("##°/s"),
	"Drone.maxTiltAngle":         fakerDigits("##°"),
	"Drone.operatingTemperature": fakerDigits("##°-###°F"),
	"Drone.batteryCapacity":      func() string { return gofakeit.RandomString([]string{"2", "3"}) + gofakeit.DigitN(3) + " mAh" },
	"Drone.batteryVoltage":       fakerDigits("##.#V"),
	"Drone.batteryWeight":        fakerDigits("### g"),
	"Drone.chargingTemperature":  fakerDigits("##°-###°F"),
	"Drone.maxChargingPower":     fakerDigits("##W"),
	"Drone.maxResolution":        fakerDigits("##MP"),
}
