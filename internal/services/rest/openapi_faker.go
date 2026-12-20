package rest

import (
	"encoding/base64"
	"fmt"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/getkin/kin-openapi/openapi3"
	"golang.org/x/text/language"
)

// WireMock's x-faker names are independent of the backing data library.
var openAPIFakers = map[string]func() string{
	"name.name":             gofakeit.Name,
	"name.first_name":       gofakeit.FirstName,
	"name.last_name":        gofakeit.LastName,
	"name.title":            gofakeit.JobTitle,
	"name.prefix":           gofakeit.NamePrefix,
	"name.suffix":           gofakeit.NameSuffix,
	"name.username":         gofakeit.Username,
	"name.name_with_middle": nameWithMiddle,
	"id.alphanumeric_id":    func() string { return gofakeit.LetterN(6) + gofakeit.DigitN(6) },
	"id.uuid":               gofakeit.UUID,
	"date_and_time.birthday": func() string {
		today := time.Now().UTC()
		return gofakeit.DateRange(today.AddDate(-99, 0, 0), today).Format(time.DateOnly)
	},
	"date_and_time.past_date_time":   func() string { return gofakeit.PastDate().UTC().Format(time.RFC3339Nano) },
	"date_and_time.future_date_time": func() string { return gofakeit.FutureDate().UTC().Format(time.RFC3339Nano) },
	"uri.url":                        gofakeit.URL,
	"lorem.word":                     gofakeit.LoremIpsumWord,
	"lorem.sentence":                 func() string { return gofakeit.LoremIpsumSentence(8) },
	"lorem.paragraph":                func() string { return gofakeit.LoremIpsumParagraph(1, 3, 8, " ") },
	"currency.code":                  gofakeit.CurrencyShort,
	"address.street_address":         gofakeit.Street,
	"address.secondary_address":      func() string { return "Apt. " + gofakeit.StreetNumber() },
	"address.state":                  gofakeit.State,
	"address.city_name":              gofakeit.City,
	"address.postcode":               gofakeit.Zip,
	"country.name":                   gofakeit.Country,
	"country.code2":                  gofakeit.CountryAbr,
	"country.code3": func() string {
		region, _ := language.ParseRegion(gofakeit.CountryAbr())
		return region.ISO3()
	},
	"phone_number.phone_number": gofakeit.PhoneFormatted,
	"avatar.image": func() string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(gofakeit.ImagePng(32, 32))
	},
}

func nameWithMiddle() string {
	return gofakeit.FirstName() + " " + gofakeit.MiddleName() + " " + gofakeit.LastName()
}

func (b *sampleBudget) fakerSample(s *openapi3.Schema, extension any) (string, error) {
	name, ok := extension.(string)
	makeValue := openAPIFakerGenerator(name)
	if !ok || makeValue == nil {
		return "", fmt.Errorf("unsupported OpenAPI x-faker %q", name)
	}
	if !s.Type.Permits("string") || (!b.dialect31 && s.Type.IsMultiple()) {
		return "", fmt.Errorf("x-faker %q requires a string schema", name)
	}
	for range 16 {
		value := makeValue()
		if value != "" && s.VisitJSON(value, sampleOptions(b.dialect31)...) == nil {
			return value, nil
		}
	}
	return "", fmt.Errorf("x-faker %q could not satisfy the string schema", name)
}
