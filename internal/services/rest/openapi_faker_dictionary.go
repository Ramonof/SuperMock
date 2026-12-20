package rest

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"github.com/brianvoe/gofakeit/v7"
)

// The English resources linked by WireMock's OpenAPI guide have a different
// namespace from the response-template random helper.
//
//go:embed javafaker/en.json
var javaFakerEnglish []byte

//go:embed javafaker/phrases.json
var javaFakerPhrases []byte

var javaFakerRef = regexp.MustCompile(`#\{([a-zA-Z_][\w.-]*)\}`)

// Only imports using an extended key need the larger Java Faker dictionaries.
// All references are from the checked-in data, never from schema expressions.
var javaFakerGenerators = sync.OnceValue(func() map[string]func() string {
	var rows map[string][]string
	var phrases map[string][][]string
	if err := json.Unmarshal(javaFakerEnglish, &rows); err != nil {
		panic(err)
	}
	if err := json.Unmarshal(javaFakerPhrases, &phrases); err != nil {
		panic(err)
	}
	generators := make(map[string]func() string, len(rows)+len(phrases)+1)
	generators["id_number.ssn_valid"] = fakerUSNumber
	for key, columns := range phrases {
		generators[key] = func() string {
			words := make([]string, len(columns))
			for i, column := range columns {
				words[i] = gofakeit.RandomString(column)
			}
			return strings.Join(words, " ")
		}
	}
	for key, values := range rows {
		generators[key] = func() string {
			value := gofakeit.RandomString(values)
			if strings.Contains(value, "#{") {
				return javaFakerRef.ReplaceAllStringFunc(value, func(ref string) string {
					return generators[ref[2:len(ref)-1]]()
				})
			}
			return fillJavaFakerMask(key, value)
		}
	}
	return generators
})

func openAPIFakerGenerator(name string) func() string {
	// The explicit WireMock overrides (including the PNG avatar) take priority.
	if gen := openAPIFakers[name]; gen != nil {
		return gen
	}
	return javaFakerGenerators()[name]
}

func fillJavaFakerMask(key, value string) string {
	// Restrict replacements to known masks. Other values can contain legitimate
	// punctuation, for example C#, Markdown headings and question marks.
	switch key {
	case "address.building_number", "address.postcode", "address.secondary_address",
		"app.version", "cell_phone.formats", "phone_number.formats",
		"educator.tertiary.degree.course_number", "id_number.invalid",
		"restaurant.name_prefix", "star_wars.call_numbers", "vehicle.license_plate":
	default:
		switch {
		case strings.HasPrefix(key, "finance.credit_card."):
			// Card masks are slash-delimited and end in L for the Luhn digit.
			body := gofakeit.Numerify(strings.TrimSuffix(strings.TrimPrefix(value, "/"), "L/"))
			checked := withLuhnCheck(strings.ReplaceAll(body, "-", ""))
			return body + checked[len(checked)-1:]
		case strings.HasPrefix(key, "address.postcode_by_state."),
			strings.HasPrefix(key, "finance.vat_number."), strings.HasPrefix(key, "vehicle.license_plate_by_state."):
		default:
			return value
		}
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '#':
			return rune('0' + gofakeit.Number(0, 9))
		case '?':
			return rune('A' + gofakeit.Number(0, 25))
		}
		return r
	}, value)
}
