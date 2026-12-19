package rest

import (
	"strconv"

	"github.com/brianvoe/gofakeit/v7"
)

// Measurement fields name the unit. Use a number helper for the quantity.
var measurementFakers = map[string]func() string{
	"Measurement.height":            fakerChoice("foot", "inch"),
	"Measurement.length":            fakerChoice("mile", "yard", "foot"),
	"Measurement.volume":            fakerChoice("gallon", "pint", "quart", "cup", "fluid ounce", "teaspoon", "tablespoon"),
	"Measurement.weight":            fakerChoice("ton", "ounce", "pound"),
	"Measurement.metricHeight":      fakerChoice("meter", "centimeter"),
	"Measurement.metricLength":      fakerChoice("meter", "kilometer", "millimeter", "centimeter", "decimeter", "hectometer", "dekameter"),
	"Measurement.metricVolume":      fakerChoice("liter", "milliliter"),
	"Measurement.metricWeight":      fakerChoice("kilogram", "gram", "milligram", "decigram", "centigram", "dekagram", "hectogram"),
	"Weather.description":           fakerChoice("Clear skies", "Overcast", "Light rain", "Heavy rain", "Patchy fog", "Snow showers", "Thunderstorms", "Partly cloudy", "Sunny", "Windy", "Drizzle", "Hail"),
	"Weather.temperatureCelsius":    func() string { return strconv.Itoa(gofakeit.Number(-40, 50)) },
	"Weather.temperatureFahrenheit": func() string { return strconv.Itoa(gofakeit.Number(-40, 122)) },
}
