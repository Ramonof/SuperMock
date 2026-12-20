package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

// Cloud's response-template keys use different names from OpenAPI x-faker.
var templateFakers = stringFakers(
	baseFakers, commerceFakers, technologyFakers, textFakers,
	natureFakers, foodFakers, transportFakers, educationFakers,
	sportsFakers, geographyFakers, measurementFakers, hardwareFakers,
	mediaFakers, cloudFakers, hashingFakers, dictionaryFakers,
	codeFakers, droneFakers, compositeFakers, sipFakers,
	financeFakers, medicalFakers, identityFakers,
)

func stringFakers(groups ...map[string]func() string) map[string]func() string {
	result := make(map[string]func() string)
	for _, group := range groups {
		for key, fn := range group {
			if result[key] != nil {
				panic("duplicate Faker key: " + key)
			}
			result[key] = fn
		}
	}
	return result
}

var baseFakers = map[string]func() string{
	"Number.digit": func() string { return gofakeit.DigitN(1) },
	"Internet.url": gofakeit.URL,
	"Internet.image": func() string {
		return fmt.Sprintf("https://picsum.photos/%d/%d", gofakeit.Number(64, 1024), gofakeit.Number(64, 1024))
	},

	"Internet.domainWord": func() string {
		name, _, _ := strings.Cut(gofakeit.DomainName(), ".")
		return name
	},
	"Internet.domainName":   gofakeit.DomainName,
	"Internet.domainSuffix": gofakeit.DomainSuffix,
	"Internet.httpMethod":   gofakeit.HTTPMethod,
	"Internet.macAddress":   gofakeit.MacAddress,
	"Internet.ipV4Cidr":     func() string { return gofakeit.IPv4Address() + "/" + strconv.Itoa(gofakeit.Number(1, 31)) },
	"Internet.ipV6Cidr":     func() string { return gofakeit.IPv6Address() + "/" + strconv.Itoa(gofakeit.Number(1, 127)) },
	"Internet.uuid":         gofakeit.UUID,
	"Internet.uuidv3":       fakerUUIDv3,
	"Internet.userAgent":    gofakeit.UserAgent,
	"Internet.slug":         func() string { return gofakeit.LoremIpsumWord() + "_" + gofakeit.LoremIpsumWord() },
	"Internet.password":     func() string { return gofakeit.Password(true, true, true, false, false, gofakeit.Number(8, 16)) },
	"Internet.emailAddress": gofakeit.Email,
	"Internet.safeEmailAddress": func() string {
		return strings.ToLower(gofakeit.LetterN(10)) + "@" + gofakeit.RandomString([]string{"example.com", "example.org", "example.net"})
	},
	"Internet.ipV4Address":           gofakeit.IPv4Address,
	"Internet.getIpV4Address":        gofakeit.IPv4Address,
	"Internet.ipV6Address":           gofakeit.IPv6Address,
	"Internet.getIpV6Address":        gofakeit.IPv6Address,
	"Internet.publicIpV4Address":     fakerPublicIPv4,
	"Internet.getPublicIpV4Address":  fakerPublicIPv4,
	"Internet.privateIpV4Address":    fakerPrivateIPv4,
	"Internet.getPrivateIpV4Address": fakerPrivateIPv4,
	"Internet.botUserAgentAny": func() string {
		return gofakeit.RandomString([]string{
			"Googlebot/2.1 (+http://www.google.com/bot.html)",
			"bingbot/2.0 (+http://www.bing.com/bingbot.htm)",
			"DuckDuckBot/1.1; (+http://duckduckgo.com/duckduckbot.html)",
		})
	},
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

func fakerChoice(values ...string) func() string {
	return func() string { return gofakeit.RandomString(values) }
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

var templateIntegerFakers = map[string]func() int64{
	"Sip.rtpPort":                    fakerRTPPort,
	"Sip.messagingPort":              fakerMessagingPort,
	"Sip.provisionalResponseCode":    fakerSIPCode(100, 180, 181, 182, 183, 199),
	"Sip.successResponseCode":        fakerSIPCode(200, 202),
	"Sip.redirectResponseCode":       fakerSIPCode(300, 301, 302, 305, 380),
	"Sip.clientErrorResponseCode":    fakerSIPCode(400, 401, 402, 403, 404, 405, 406, 407, 408, 409, 410, 413, 414, 415, 416, 420, 421, 422, 423, 480, 481, 482, 483, 484, 485, 486, 487, 488, 491, 493),
	"Sip.serverErrorResponseCode":    fakerSIPCode(500, 501, 502, 503, 504, 505, 513, 555, 580),
	"Sip.globalErrorResponseCode":    fakerSIPCode(600, 603, 604, 606, 607),
	"Hearthstone.battlegroundsScore": func() int64 { return int64(gofakeit.Number(0, 16000)) },
	"Barcode.ean8":                   fakerBarcode(8),
	"Barcode.gtin8":                  fakerBarcode(8),
	"Barcode.gtin13":                 fakerBarcode(13),
	"Barcode.ean13":                  fakerBarcode(13),
	"Barcode.gtin14":                 fakerBarcode(14),
	"Barcode.gtin12":                 fakerBarcode(12),
	"Internet.port":                  func() int64 { return int64(gofakeit.Number(0, 65535)) },
	"Number.randomDigit":             func() int64 { return int64(gofakeit.Number(0, 9)) },
	"Number.randomDigitNotZero":      func() int64 { return int64(gofakeit.Number(1, 9)) },
	"Number.positive":                func() int64 { return int64(gofakeit.Number(1, math.MaxInt32-1)) },
	"Number.negative":                func() int64 { return int64(gofakeit.Number(math.MinInt32, -1)) },
	"Number.randomNumber":            func() int64 { return int64(gofakeit.Uint64()) },
}

func templateFaker(value any) (func() (any, int), error) {
	key, ok := value.(string)
	if !ok {
		return nil, errors.New("random requires a string Faker key")
	}
	switch key {
	case "Sip.bodyBytes":
		return fakerSDPBytes, nil
	case "Bool.bool":
		return fakerBool, nil
	case "Vehicle.carOptions":
		return vehicleOptions, nil
	case "Vehicle.standardSpecs":
		return vehicleSpecs, nil
	case "Lorem.words":
		return fakerWords, nil
	}
	if generate := templateFakers[key]; generate != nil {
		return func() (any, int) {
			v := generate()
			return v, len(v)
		}, nil
	}
	if generate := templateIntegerFakers[key]; generate != nil {
		return func() (any, int) {
			v := strconv.FormatInt(generate(), 10)
			return json.Number(v), len(v)
		}, nil
	}
	return nil, fmt.Errorf("unsupported Faker key %.80q", key)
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
	result, size := generate()
	if size > limit || size > maxTemplateOutput-r.randomBytes {
		return nil, errors.New("generated template values exceed size limit")
	}
	r.randomBytes += size
	return result, nil
}
