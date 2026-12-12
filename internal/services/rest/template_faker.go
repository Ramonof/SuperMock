package rest

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

// Cloud's response-template keys use different names from OpenAPI x-faker.
var templateFakers = map[string]func() string{
	"Address.state":               gofakeit.State,
	"Address.country":             gofakeit.Country,
	"Address.stateAbbr":           gofakeit.StateAbr,
	"Address.countryCode":         gofakeit.CountryAbr,
	"Address.city":                gofakeit.City,
	"Address.cityName":            gofakeit.City,
	"Address.cityPrefix":          gofakeit.StreetPrefix,
	"Address.citySuffix":          gofakeit.StreetSuffix,
	"Address.zipCode":             gofakeit.Zip,
	"Address.postcode":            gofakeit.Zip,
	"Address.zipCodePlus4":        func() string { return gofakeit.Zip() + "-" + gofakeit.DigitN(4) },
	"Address.timeZone":            gofakeit.TimeZoneRegion,
	"Address.mailBox":             func() string { return "PO Box " + gofakeit.DigitN(3) },
	"Address.streetAddressNumber": fakerHouseNumber,
	"Address.buildingNumber":      func() string { return gofakeit.DigitN(uint(gofakeit.Number(3, 5))) },
	"Address.streetPrefix":        gofakeit.StreetPrefix,
	"Address.streetSuffix":        gofakeit.StreetName,
	"Address.streetName":          fakerStreetName,
	"Address.streetAddress":       fakerStreetAddress,
	"Address.secondaryAddress":    gofakeit.Unit,
	"Address.fullAddress": func() string {
		return fakerStreetAddress() + ", " + gofakeit.City() + ", " + gofakeit.StateAbr() + " " + gofakeit.Zip()
	},
	"Address.latitude":                fakerLatitude,
	"Address.longitude":               fakerLongitude,
	"Address.latLon":                  func() string { return fakerLatitude() + "," + fakerLongitude() },
	"Address.lonLat":                  func() string { return fakerLongitude() + "," + fakerLatitude() },
	"Name.name":                       gofakeit.Name,
	"Name.fullName":                   gofakeit.Name,
	"Name.firstName":                  gofakeit.FirstName,
	"Name.lastName":                   gofakeit.LastName,
	"Name.nameWithMiddle":             nameWithMiddle,
	"Name.prefix":                     gofakeit.NamePrefix,
	"Name.suffix":                     gofakeit.NameSuffix,
	"Name.title":                      gofakeit.JobTitle,
	"Name.username":                   gofakeit.Username,
	"Currency.name":                   gofakeit.CurrencyLong,
	"Currency.code":                   gofakeit.CurrencyShort,
	"PhoneNumber.extension":           fakerSubscriberNumber,
	"PhoneNumber.subscriberNumber":    fakerSubscriberNumber,
	"PhoneNumber.cellPhone":           fakerNationalPhone,
	"PhoneNumber.phoneNumber":         fakerNationalPhone,
	"PhoneNumber.phoneNumberNational": fakerNationalPhone,
	"PhoneNumber.phoneNumberInternational": func() string {
		n := gofakeit.Phone()
		return "+1 " + n[:3] + "-" + n[3:6] + "-" + n[6:]
	},
}

func fakerSubscriberNumber() string { return gofakeit.DigitN(4) }

func fakerHouseNumber() string   { return strconv.Itoa(gofakeit.Number(1, 1000)) }
func fakerStreetName() string    { return gofakeit.LastName() + " " + gofakeit.StreetName() }
func fakerStreetAddress() string { return fakerHouseNumber() + " " + fakerStreetName() }
func fakerLatitude() string      { return strconv.FormatFloat(gofakeit.Latitude(), 'f', 8, 64) }
func fakerLongitude() string     { return strconv.FormatFloat(gofakeit.Longitude(), 'f', 8, 64) }

func fakerNationalPhone() string {
	n := gofakeit.Phone()
	return "(" + n[:3] + ") " + n[3:6] + "-" + n[6:]
}

func templateFaker(value any) (func() string, error) {
	key, ok := value.(string)
	if !ok {
		return nil, errors.New("random requires a string Faker key")
	}
	generate := templateFakers[key]
	if generate == nil {
		return nil, fmt.Errorf("unsupported Faker key %.80q", key)
	}
	return generate, nil
}

func (p *templateParser) parseFaker(args, close string, depth int) (*templateHelperCall, string, error) {
	p.count++
	if p.count > 4096 {
		return nil, "", errors.New("too many template expressions")
	}
	part, tail, err := p.operand(args, depth+1)
	if err != nil {
		return nil, "", err
	}
	rest, closed := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\n"), close)
	if !closed {
		return nil, "", errors.New("random requires exactly one Faker key")
	}
	if part.field == "constant" {
		if _, err := templateFaker(part.constant); err != nil {
			return nil, "", err
		}
	}
	return &templateHelperCall{name: "random", args: []templatePart{part}}, rest, nil
}

func (r *templateRenderer) fakerValue(key templatePart, scope []loopItem, limit int) (any, error) {
	value, err := r.operandValue(key, scope)
	if err != nil {
		return nil, err
	}
	generate, err := templateFaker(value)
	if err != nil {
		return nil, err
	}
	result := generate()
	if len(result) > limit || len(result) > maxTemplateOutput-r.randomBytes {
		return nil, errors.New("generated template values exceed size limit")
	}
	r.randomBytes += len(result)
	return result, nil
}
