package rest

import (
	"strings"

	"github.com/brianvoe/gofakeit/v7"
	"golang.org/x/text/language"
)

// The backing address data also contains territories and historical codes.
// Limit ISO and flag output to two-letter regions with a known ISO-3 code.
func fakerCountryRegion() language.Region {
	for range 16 {
		code := strings.ToUpper(gofakeit.CountryAbr())
		region, err := language.ParseRegion(code)
		if err == nil && region.IsCountry() && len(region.String()) == 2 && len(region.ISO3()) == 3 && region.ISO3() != "ZZZ" {
			return region
		}
	}
	return language.MustParseRegion("US")
}

func fakerFlag() string {
	code := fakerCountryRegion().String()
	return string([]rune{0x1F1E6 + rune(code[0]-'A'), 0x1F1E6 + rune(code[1]-'A')})
}

func fakerCapital() string {
	return gofakeit.RandomString([]string{"Accra", "Bangkok", "Berlin", "Bogotá", "Buenos Aires", "Cairo", "Canberra", "Helsinki", "Jakarta", "Lima", "Lisbon", "Madrid", "Mexico City", "Nairobi", "New Delhi", "Oslo", "Ottawa", "Paris", "Rome", "Seoul", "Tokyo", "Vienna", "Warsaw", "Wellington"})
}

var geographyFakers = map[string]func() string{
	"Country.name":               gofakeit.Country,
	"Country.flag":               fakerFlag,
	"Country.currency":           gofakeit.CurrencyLong,
	"Country.currencyCode":       gofakeit.CurrencyShort,
	"Country.capital":            fakerCapital,
	"Country.countryCode2":       func() string { return fakerCountryRegion().String() },
	"Country.countryCode3":       func() string { return fakerCountryRegion().ISO3() },
	"Nation.flag":                fakerFlag,
	"Nation.language":            fakerChoice("Arabic", "Bengali", "English", "Finnish", "French", "German", "Hindi", "Italian", "Japanese", "Korean", "Polish", "Portuguese", "Russian", "Spanish", "Swahili", "Turkish"),
	"Nation.isoCountry":          func() string { return fakerCountryRegion().String() },
	"Nation.nationality":         fakerChoice("Argentinian", "Australian", "Austrian", "Brazilian", "Canadian", "Colombian", "Egyptian", "Finnish", "French", "Ghanaian", "Indian", "Italian", "Japanese", "Kenyan", "Norwegian", "Spanish", "Thai"),
	"Nation.capitalCity":         fakerCapital,
	"Nation.isoLanguage":         fakerChoice("ar", "bn", "en", "fi", "fr", "de", "hi", "it", "ja", "ko", "pl", "pt", "ru", "es", "sw", "tr"),
	"Compass.word":               fakerChoice("North", "Northeast", "East", "Southeast", "South", "Southwest", "West", "Northwest"),
	"Compass.abbreviation":       fakerChoice("N", "NE", "E", "SE", "S", "SW", "W", "NW"),
	"Compass.azimuth":            fakerChoice("0", "45", "90", "135", "180", "225", "270", "315"),
	"Mountain.name":              fakerChoice("Denali", "Mount Fuji", "Mont Blanc", "Matterhorn", "Kilimanjaro", "Mount Everest", "Aconcagua", "Mount Elbrus", "K2", "Mount Kenya", "Mount Cook", "Mount Rainier"),
	"Mountain.range":             fakerChoice("Alps", "Andes", "Himalayas", "Rocky Mountains", "Carpathians", "Apennines", "Pyrenees", "Atlas Mountains", "Caucasus", "Karakoram"),
	"Mountaineering.mountaineer": fakerChoice("Junko Tabei", "Tenzing Norgay", "Edmund Hillary", "Wanda Rutkiewicz", "Lynn Hill", "Reinhold Messner", "George Mallory", "Gerlinde Kaltenbrunner"),
	"Australia.locations":        fakerChoice("Adelaide", "Brisbane", "Canberra", "Darwin", "Hobart", "Melbourne", "Perth", "Sydney", "Alice Springs", "Cairns"),
	"Australia.states":           fakerChoice("New South Wales", "Queensland", "South Australia", "Tasmania", "Victoria", "Western Australia"),
	"Australia.animals":          fakerChoice("kangaroo", "koala", "wombat", "platypus", "echidna", "emu", "wallaby", "quokka"),
}
