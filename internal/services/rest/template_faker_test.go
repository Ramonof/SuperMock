package rest

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func fakerHTTPValue(t *testing.T, key string) string {
	t.Helper()
	stub := models.RestStub{Name: "faker", Type: "template", Method: "GET", Path: "/sample", ResponseBody: "{{{random '" + key + "'}}}"}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, httptest.NewRequest("GET", "/projects/1/sample", nil))
	if w.Code != 200 {
		t.Fatalf("%s: HTTP %d: %s", key, w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestTemplateFakerPhoneNumber(t *testing.T) {
	const national = `^\([2-9]\d{2}\) [2-9]\d{2}-\d{4}$`
	for name, pattern := range map[string]string{
		"extension": `^\d{4}$`, "subscriberNumber": `^\d{4}$`,
		"cellPhone": national, "phoneNumber": national, "phoneNumberNational": national,
		"phoneNumberInternational": `^\+1 [2-9]\d{2}-[2-9]\d{2}-\d{4}$`,
	} {
		got := fakerHTTPValue(t, "PhoneNumber."+name)
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("%s generated %q", name, got)
		}
	}
}

func TestTemplateFakerNumber(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	for key, bounds := range map[string][2]int64{
		"randomDigit": {0, 9}, "randomDigitNotZero": {1, 9},
		"positive": {1, math.MaxInt32 - 1}, "negative": {math.MinInt32, -1},
		"randomNumber": {math.MinInt64, math.MaxInt64},
	} {
		got, err := RenderMessageTemplate(`{"n":{{random 'Number.`+key+`'}}}`, req, nil)
		var result struct{ N *int64 }
		if err != nil || json.Unmarshal(got, &result) != nil || result.N == nil || *result.N < bounds[0] || *result.N > bounds[1] {
			t.Errorf("%s: %s, %v", key, got, err)
		}
	}
	got, err := RenderMessageTemplate(`{"digit":{{random 'Number.digit'}}}`, req, nil)
	if err != nil || !regexp.MustCompile(`^\{"digit":"[0-9]"\}$`).Match(got) {
		t.Fatal(string(got), err)
	}
	if n := fakerHTTPValue(t, "Number.negative"); !strings.HasPrefix(n, "-") {
		t.Fatal(n)
	}
	r := templateRenderer{randomBytes: maxTemplateOutput}
	if _, err := r.render(`{{random 'Number.randomDigit'}}`, 32); err == nil {
		t.Fatal("numeric generator exceeded response budget")
	}
}

func TestTemplateFakerAddresses(t *testing.T) {
	for name, pattern := range map[string]string{
		"state": `\S`, "country": `\S`, "stateAbbr": `^[A-Z]{2}$`, "countryCode": `^[A-Z]{2}$`,
		"city": `\S`, "cityName": `\S`, "citySuffix": `\S`, "cityPrefix": `\S`,
		"streetName": `\S+ .+`, "streetPrefix": `\S`, "streetSuffix": `\S`,
		"zipCode": `^\d{5}$`, "postcode": `^\d{5}$`, "zipCodePlus4": `^\d{5}-\d{4}$`,
		"mailBox": `^PO Box \d+$`, "buildingNumber": `^\d+$`, "streetAddressNumber": `^([1-9]\d{0,2}|1000)$`,
		"streetAddress": `^\d+ \S`, "secondaryAddress": `\S+ \d+`, "fullAddress": `^\d+ .+, .+, [A-Z]{2} \d{5}$`,
		"timeZone": `\S`,
	} {
		got := fakerHTTPValue(t, "Address."+name)
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("%s generated %q", name, got)
		}
	}
	for name, bounds := range map[string][]float64{"latitude": {90}, "longitude": {180}, "latLon": {90, 180}, "lonLat": {180, 90}} {
		got := strings.Split(fakerHTTPValue(t, "Address."+name), ",")
		if len(got) != len(bounds) {
			t.Fatalf("%s generated %q", name, got)
		}
		for i, s := range got {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || v < -bounds[i] || v > bounds[i] || !regexp.MustCompile(`^-?\d+\.\d{8}$`).MatchString(s) {
				t.Errorf("%s coordinate %d = %q", name, i, s)
			}
		}
	}
}

func TestTemplateFakerNamesAndCurrencies(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range []struct{ key, pattern string }{
		{"Name.name", `\S+ .+`}, {"Name.fullName", `\S+ .+`},
		{"Name.nameWithMiddle", `\S+ \S+ .+`}, {"Name.firstName", `\S`},
		{"Name.lastName", `\S`}, {"Name.prefix", `\S`}, {"Name.suffix", `\S`},
		{"Name.title", `\S`}, {"Name.username", `\S`},
		{"Currency.code", `^[A-Z]{3}$`}, {"Currency.name", `\S`},
	} {
		match := regexp.MustCompile(tc.pattern)
		got, err := r.render("{{ random '"+tc.key+"' }}", 256)
		if err != nil || !match.MatchString(got) {
			t.Errorf("%s = %q, %v", tc.key, got, err)
		}
	}
	r = templateRenderer{bodyRead: true, body: `["Currency.code","Name.firstName"]`}
	got, err := r.render("{{#each (jsonPath request.body '$') as |key|}}{{random key}};{{/each}} {{#if (random 'Name.lastName')}}ok{{/if}}", 256)
	if err != nil || !regexp.MustCompile(`^[A-Z]{3};.+; ok$`).MatchString(got) {
		t.Fatal(got, err)
	}
}

func TestTemplateFakerValidation(t *testing.T) {
	for _, src := range []string{"{{random}}", "{{random 123}}", "{{random 'unknown'}}", "{{random 'Name.name' 'Currency.name'}}", "{{random 'name.first_name'}}"} {
		if _, err := parseRequestTemplate(src); err == nil {
			t.Errorf("accepted %q", src)
		}
	}
	r := templateRenderer{bodyRead: true, body: `{"key":"unknown"}`}
	if _, err := r.render("{{random (jsonPath request.body '$.key')}}", 256); err == nil || !strings.Contains(err.Error(), "unsupported Faker key") {
		t.Fatal(err)
	}
	if _, err := r.render("{{random 'Currency.code'}}", 2); err == nil {
		t.Fatal("accepted oversized header")
	}
	r.randomBytes = maxTemplateOutput - 3
	if _, err := r.render("{{random 'Currency.code'}}", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := r.render("{{random 'Currency.code'}}", 3); err == nil {
		t.Fatal("exceeded shared generator budget")
	}
}
