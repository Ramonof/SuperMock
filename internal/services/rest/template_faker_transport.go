package rest

import (
	"encoding/json"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var (
	vehicleFabric   = fakerChoice("Leather", "Cloth", "Vinyl", "Suede", "Velour", "Faux leather")
	vehicleInterior = fakerChoice("Black", "Charcoal", "Ivory", "Gray", "Brown", "Beige", "Tan", "Blue")
	vehicleOptions  = fakerEquipment("Heated seats", "Rear camera", "Roof rack", "Sunroof", "Fog lights", "Remote start", "Wireless charging", "Parking sensors", "Alloy wheels", "Sport package", "Navigation", "Cruise control")
	vehicleSpecs    = fakerEquipment("Front airbags", "ABS", "Traction control", "Power steering", "Seat belts", "Rear defroster", "Power windows", "Spare tire", "Stability control", "Air conditioning", "Central locking", "Child safety locks")
)

var transportFakers = map[string]func() string{
	"Vehicle.make":             gofakeit.CarMaker,
	"Vehicle.manufacturer":     gofakeit.CarMaker,
	"Vehicle.model":            gofakeit.CarModel,
	"Vehicle.makeAndModel":     fakerChoice("Toyota Corolla", "Ford Fiesta", "Honda Civic", "Volkswagen Golf", "BMW X3", "Mazda CX-5", "Kia Sportage", "Subaru Outback", "Nissan Leaf", "Renault Clio", "Volvo XC60", "Hyundai Tucson"),
	"Vehicle.color":            gofakeit.Color,
	"Vehicle.style":            fakerChoice("Sedan", "Coupe", "Convertible", "Hatchback", "Wagon", "SUV", "Pickup", "Minivan"),
	"Vehicle.carType":          gofakeit.CarType,
	"Vehicle.upholsteryColor":  vehicleInterior,
	"Vehicle.upholsteryFabric": vehicleFabric,
	"Vehicle.upholstery":       func() string { return vehicleInterior() + " " + vehicleFabric() },
	"Vehicle.driveType":        fakerChoice("Front-wheel drive", "Rear-wheel drive", "All-wheel drive", "Four-wheel drive"),
	"Vehicle.fuelType":         gofakeit.CarFuelType,
	"Vehicle.engine":           fakerChoice("1.2L I3", "1.6L I4", "2.0L I4", "2.5L I4", "3.0L V6", "3.5L V6", "5.0L V8"),
	"Vehicle.doors":            fakerChoice("2", "3", "4", "5"),
	"Vehicle.transmission":     gofakeit.CarTransmissionType,
	"Vehicle.vin":              fakerVIN,
	"Vehicle.licensePlate":     func() string { return strings.ToUpper(gofakeit.LetterN(3)) + "-" + gofakeit.DigitN(4) },
	"Aviation.aircraft":        gofakeit.AirlineAirplane,
	"Aviation.airport":         gofakeit.AirlineAirport,
	"Aviation.airline":         fakerChoice("Air Canada", "KLM", "Air France", "United Airlines", "Emirates", "Japan Airlines", "Qantas", "Lufthansa", "Singapore Airlines", "Finnair"),
	"Aviation.flight":          gofakeit.AirlineFlightNumber,
	"Aviation.METAR":           fakerChoice("METAR EGLL 101250Z 25008KT 9999 FEW030 16/09 Q1016", "METAR EDDF 191020Z 13006KT CAVOK 20/10 Q1023", "METAR YSSY 040530Z 04012KT 9999 SCT025 25/16 Q1012", "METAR EHAM 151855Z 27014KT 6000 -RA BKN015 11/09 Q1004"),
}

func fakerEquipment(options ...string) func() (any, int) {
	return func() (any, int) {
		n := gofakeit.Number(5, 9)
		pool := append([]string(nil), options...)
		result := make([]any, n)
		for i := range result {
			j := gofakeit.Number(i, len(pool)-1)
			pool[i], pool[j] = pool[j], pool[i]
			result[i] = pool[i]
		}
		encoded, _ := json.Marshal(result)
		return result, len(encoded)
	}
}

// Generate a synthetic VIN shape and check digit, without claiming that its
// manufacturer, plant or serial number corresponds to a registered vehicle.
func fakerVIN() string {
	const letters = "ABCDEFGHJKLMNPRSTUVWXYZ"
	const alphabet = letters + "0123456789"
	const years = "ABCDEFGHJKLMNPRSTVWXY123456789"
	var vin [17]byte
	for i := range vin {
		chars := alphabet
		switch {
		case i == 6:
			chars = letters
		case i == 9:
			chars = years
		case i >= 11:
			chars = "0123456789"
		}
		vin[i] = chars[gofakeit.Number(0, len(chars)-1)]
	}
	vin[8] = vinCheckDigit(vin)
	return string(vin[:])
}

// 49 CFR 565.15(c), Tables III and IV. The ninth position has zero weight.
func vinCheckDigit(vin [17]byte) byte {
	values := [26]int{1, 2, 3, 4, 5, 6, 7, 8, 0, 1, 2, 3, 4, 5, 0, 7, 0, 9, 2, 3, 4, 5, 6, 7, 8, 9}
	weights := [17]int{8, 7, 6, 5, 4, 3, 2, 10, 0, 9, 8, 7, 6, 5, 4, 3, 2}
	sum := 0
	for i, ch := range vin {
		value := int(ch - '0')
		if ch >= 'A' && ch <= 'Z' {
			value = values[ch-'A']
		}
		sum += value * weights[i]
	}
	return "0123456789X"[sum%11]
}
