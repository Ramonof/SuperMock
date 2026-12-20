package rest

import (
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// Field names are hints only. Accept a candidate intact after schema
// validation, so a short maxLength never truncates a name or a Unicode rune.
func inferOpenAPIString(s *openapi3.Schema, field string) (string, bool) {
	if s.Format != "" || field == "" || len(field) > 128 {
		return "", false
	}
	name := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(field))
	var value string
	switch name {
	case "email", "emailaddress":
		value = sampleString("email")
	case "hostname":
		value = sampleString("hostname")
	case "url", "uri", "website", "homepage":
		value = sampleString("uri")
	case "ip", "ipaddress", "ipv4", "ipv4address":
		value = sampleString("ipv4")
	case "ipv6", "ipv6address":
		value = sampleString("ipv6")
	case "uuid", "guid":
		value = sampleString("uuid")
	case "date":
		value = sampleString("date")
	case "createdat", "updatedat", "timestamp", "datetime":
		value = sampleString("date-time")
	default:
		key := inferredOpenAPIFakers[name]
		if key == "" {
			return "", false
		}
		value = openAPIFakerGenerator(key)()
	}
	return value, value != "" && s.VisitJSON(value) == nil
}

var inferredOpenAPIFakers = map[string]string{
	"dateofbirth": "date_and_time.birthday", "birthdate": "date_and_time.birthday", "birthday": "date_and_time.birthday", "dob": "date_and_time.birthday",
	"firstname": "name.first_name", "givenname": "name.first_name",
	"lastname": "name.last_name", "familyname": "name.last_name", "surname": "name.last_name",
	"fullname": "name.name", "username": "name.username", "jobtitle": "name.title",
	"companyname": "company.name", "company": "company.name",
	"phone": "phone_number.phone_number", "phonenumber": "phone_number.phone_number", "mobilephone": "phone_number.phone_number",
	"streetaddress": "address.street_address", "streetname": "address.street_name", "fulladdress": "address.full_address",
	"city": "address.city_name", "cityname": "address.city_name",
	"zipcode": "address.postcode", "postalcode": "address.postcode", "postcode": "address.postcode",
	"country": "country.name", "countryname": "country.name", "countrycode": "country.code2",
	"countrycode2": "country.code2", "countrycode3": "country.code3", "currencycode": "currency.code",
}
