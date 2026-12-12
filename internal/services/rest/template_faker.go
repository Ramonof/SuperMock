package rest

import (
	"errors"
	"fmt"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

// Cloud's response-template keys use different names from OpenAPI x-faker.
var templateFakers = map[string]func() string{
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
