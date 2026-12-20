package rest

import (
	"fmt"
	"strings"
	"time"

	"github.com/brianvoe/gofakeit/v7"
)

var financeFakers = map[string]func() string{
	"Business.creditCardNumber": func() string {
		return gofakeit.RandomString([]string{"5018", "5020", "5038", "6304", "6759"}) + gofakeit.Numerify("-####-####-####")
	},
	"Business.securityCode":     fakerDigits("###"),
	"Business.creditCardExpiry": func() string { return time.Now().UTC().AddDate(0, 0, gofakeit.Number(1, 7300)).Format(time.DateOnly) },
	"Finance.creditCard": func() string {
		digits := withLuhnCheck(gofakeit.RandomString([]string{"424242", "555555"}) + gofakeit.DigitN(9))
		return digits[:4] + "-" + digits[4:8] + "-" + digits[8:12] + "-" + digits[12:]
	},
	"Finance.bic": func() string {
		bic := strings.ToUpper(gofakeit.LetterN(4)) + fakerBankCountry() + gofakeit.DigitN(2)
		if gofakeit.Bool() {
			bic += gofakeit.DigitN(3)
		}
		return bic
	},
	"Finance.iban": fakerIBAN,
}

var fakerBankCountry = fakerChoice("DE", "AT", "BE", "FI")

func fakerIBAN() string {
	country := fakerBankCountry()
	length := map[string]uint{"DE": 18, "AT": 16, "BE": 12, "FI": 14}[country]
	account := gofakeit.DigitN(length)
	// ISO 13616 places the country and two zeroes after the account for MOD 97.
	digits := fmt.Sprintf("%s%d%d00", account, country[0]-'A'+10, country[1]-'A'+10)
	remainder := 0
	for _, d := range digits {
		remainder = (10*remainder + int(d-'0')) % 97
	}
	return fmt.Sprintf("%s%02d%s", country, 98-remainder, account)
}
