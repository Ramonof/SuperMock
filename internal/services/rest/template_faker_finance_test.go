package rest

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestFinanceFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, financeFakers, map[string]string{"Business": "creditCardNumber creditCardExpiry securityCode", "Finance": "creditCard bic iban"})
	for field, pattern := range map[string]string{
		"Business.creditCardNumber": `^[0-9]{4}(-[0-9]{4}){3}$`,
		"Finance.creditCard":        `^[0-9]{4}(-[0-9]{4}){3}$`,
		"Finance.bic":               `^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`,
		"Business.securityCode":     `^[0-9]{3}$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 50 {
			if s := financeFakers[field](); !re.MatchString(s) {
				t.Fatal(field, s)
			}
		}
	}
	now := time.Now().UTC()
	expiry, err := time.Parse(time.DateOnly, fakerHTTPValue(t, "Business.creditCardExpiry"))
	if err != nil || expiry.Before(now) || expiry.After(now.AddDate(20, 0, 0)) {
		t.Fatal(expiry, err)
	}
}

func TestFinanceFakerCheckDigits(t *testing.T) {
	for range 100 {
		iban := fakerIBAN()
		if len(iban) != map[string]int{"DE": 22, "AT": 20, "BE": 16, "FI": 18}[iban[:2]] {
			t.Fatal(iban)
		}
		digits := fmt.Sprintf("%s%d%d%s", iban[4:], iban[0]-55, iban[1]-55, iban[2:4])
		n, ok := new(big.Int).SetString(digits, 10)
		if !ok || n.Mod(n, big.NewInt(97)).Int64() != 1 {
			t.Fatal(iban)
		}
		number := strings.ReplaceAll(financeFakers["Finance.creditCard"](), "-", "")
		sum := 0
		for i, d := range number {
			n := int(d-'0') * (2 - i%2)
			sum += n%10 + n/10
		}
		if sum%10 != 0 {
			t.Fatal(number)
		}
	}
}
