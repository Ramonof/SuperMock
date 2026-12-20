package rest

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestIdentityFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, identityFakers, map[string]string{
		"IdNumber": "valid invalid ssnValid validPtNif validSvSeSsn validEnZaSsn inValidEnZaSsn invalidSvSeSsn singaporeanFin singaporeanFinBefore2000 singaporeanUin singaporeanUinBefore2000 validZhCNSsn invalidPtNif validEsMXSsn invalidEsMXSsn peselNumber",
		"CNPJ":     "valid invalid",
		"CPF":      "valid invalid",
		"Passport": "valid",
	})
	for key, pattern := range map[string]string{
		"Passport.valid":        `^[ACXYZ0-9][0-9]{8}$`,
		"CPF.valid":             `^\d{3}\.\d{3}\.\d{3}-\d{2}$`,
		"CNPJ.valid":            `^\d{2}\.\d{3}\.\d{3}/0001-\d{2}$`,
		"IdNumber.validPtNif":   `^[123568]\d{8}$`,
		"IdNumber.validSvSeSsn": `^\d{6}-\d{4}$`,
		"IdNumber.validEnZaSsn": `^\d{10}[01]8\d$`,
		"IdNumber.validZhCNSsn": `^\d{17}[0-9X]$`,
		"IdNumber.peselNumber":  `^\d{11}$`,
		"IdNumber.validEsMXSsn": `^[A-Z]{4}\d{6}[HM][A-Z]{5}[A-Z0-9]\d$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 50 {
			if s := identityFakers[key](); !re.MatchString(s) {
				t.Fatal(key, s)
			}
		}
	}
}

func TestFakerIdentityValidation(t *testing.T) {
	clean := strings.NewReplacer(".", "", "-", "", "/", "")
	for _, pair := range [][2]string{
		{"CPF.valid", "CPF.invalid"}, {"CNPJ.valid", "CNPJ.invalid"},
		{"IdNumber.validPtNif", "IdNumber.invalidPtNif"},
		{"IdNumber.validSvSeSsn", "IdNumber.invalidSvSeSsn"},
		{"IdNumber.validEnZaSsn", "IdNumber.inValidEnZaSsn"},
		{"IdNumber.validEsMXSsn", "IdNumber.invalidEsMXSsn"},
	} {
		for index, key := range pair {
			for range 100 {
				digits := clean.Replace(identityFakers[key]())
				valid := true
				switch pair[0] {
				case "CPF.valid", "CNPJ.valid", "IdNumber.validPtNif":
					checks := 2
					if pair[0] == "IdNumber.validPtNif" {
						checks = 1
					}
					for end := len(digits) - checks; end < len(digits); end++ {
						sum := 0
						for i, d := range digits[:end] {
							weight := end + 1 - i
							if pair[0] == "CNPJ.valid" && weight > 9 {
								weight -= 8
							}
							sum += weight * int(d-'0')
						}
						expected := 11 - sum%11
						if expected >= 10 {
							expected = 0
						}
						valid = valid && int(digits[end]-'0') == expected
					}
				case "IdNumber.validEsMXSsn":
					sum := 0
					for i, d := range digits {
						value := strings.IndexRune("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", d)
						if d >= 'O' {
							value++
						}
						sum += value * (18 - i)
					}
					valid = sum%10 == 0
				default:
					sum := 0
					for i, d := range digits {
						n := int(d - '0')
						if (len(digits)-i)%2 == 0 {
							n *= 2
						}
						sum += n/10 + n%10
					}
					valid = sum%10 == 0
				}
				if valid != (index == 0) {
					t.Fatalf("%s: validation=%t", key, valid)
				}
			}
		}
	}
}

func TestFakerRegionalIdentifiers(t *testing.T) {
	for range 100 {
		ssn := fakerUSNumber()
		if len(ssn) != 11 || ssn[:3] == "000" || ssn[:3] == "666" || ssn[0] == '9' || ssn[4:6] == "00" || ssn[7:] == "0000" {
			t.Fatal("invalid SSN groups")
		}
		if !strings.HasPrefix(identityFakers["IdNumber.invalid"](), "000-") {
			t.Fatal("expected invalid SSN area")
		}
		for name, prefix := range map[string]byte{"Fin": 'G', "FinBefore2000": 'F', "Uin": 'T', "UinBefore2000": 'S'} {
			id := identityFakers["IdNumber.singaporean"+name]()
			if len(id) != 9 || id[0] != prefix {
				t.Fatal(name)
			}
			sum := 0
			for i, w := range []int{2, 7, 6, 5, 4, 3, 2} {
				sum += int(id[i+1]-'0') * w
			}
			if prefix == 'T' || prefix == 'G' {
				sum += 4
			}
			alphabet := "ABCDEFGHIZJ"
			if prefix == 'F' || prefix == 'G' {
				alphabet = "KLMNPQRTUWX"
			}
			if alphabet[10-sum%11] != id[8] {
				t.Fatal(name)
			}
		}
		cn := fakerChineseNumber()
		if _, err := time.Parse("20060102", cn[6:14]); err != nil {
			t.Fatal(err)
		}
		sum := 0
		for _, d := range cn {
			n := int(d - '0')
			if d == 'X' {
				n = 10
			}
			sum = (sum*2 + n) % 11
		}
		if sum != 1 {
			t.Fatal("incorrect Chinese check digit")
		}
		pesel := fakerPESEL()
		month, _ := strconv.Atoi(pesel[2:4])
		if month%20 < 1 || month%20 > 12 {
			t.Fatal("invalid PESEL month")
		}
		sum = 0
		for i, d := range pesel {
			sum += int(d-'0') * []int{1, 3, 7, 9}[i%4]
		}
		// The last position has weight 1, not the repeating sequence's 7.
		sum -= 6 * int(pesel[10]-'0')
		if sum%10 != 0 {
			t.Fatal("incorrect PESEL check digit")
		}
	}
}
