package rest

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/brianvoe/gofakeit/v7"
)

var identityFakers = map[string]func() string{
	"Passport.valid": func() string {
		return gofakeit.RandomString([]string{gofakeit.DigitN(1), "A", "C", "X", "Y", "Z"}) + gofakeit.DigitN(8)
	},
	"CPF.valid": fakerCPF, "CPF.invalid": wrongLastDigit(fakerCPF),
	"CNPJ.valid": fakerCNPJ, "CNPJ.invalid": wrongLastDigit(fakerCNPJ),
	"IdNumber.valid": fakerUSNumber, "IdNumber.ssnValid": fakerUSNumber,
	"IdNumber.invalid":    fakerDigits("000-##-####"),
	"IdNumber.validPtNif": fakerNIF, "IdNumber.invalidPtNif": wrongLastDigit(fakerNIF),
	"IdNumber.validSvSeSsn": fakerSwedishNumber, "IdNumber.invalidSvSeSsn": wrongLastDigit(fakerSwedishNumber),
	"IdNumber.validEnZaSsn": fakerSouthAfricanNumber, "IdNumber.inValidEnZaSsn": wrongLastDigit(fakerSouthAfricanNumber),
	"IdNumber.singaporeanFin": fakerSingaporeNumber("G"), "IdNumber.singaporeanFinBefore2000": fakerSingaporeNumber("F"),
	"IdNumber.singaporeanUin": fakerSingaporeNumber("T"), "IdNumber.singaporeanUinBefore2000": fakerSingaporeNumber("S"),
	"IdNumber.validZhCNSsn": fakerChineseNumber, "IdNumber.peselNumber": fakerPESEL,
	"IdNumber.validEsMXSsn": fakerCURP, "IdNumber.invalidEsMXSsn": wrongLastDigit(fakerCURP),
}

// All generators wrapped here end with a decimal check digit.
func wrongLastDigit(generate func() string) func() string {
	return func() string {
		s := generate()
		last := len(s) - 1
		return s[:last] + strconv.Itoa((int(s[last]-'0')+1)%10)
	}
}

func fakerUSNumber() string {
	area := gofakeit.Number(1, 898)
	if area >= 666 {
		area++
	}
	return fmt.Sprintf("%03d-%02d-%04d", area, gofakeit.Number(1, 99), gofakeit.Number(1, 9999))
}

func fakerIDDate() time.Time {
	return time.Date(gofakeit.Number(1940, 2005), time.Month(gofakeit.Number(1, 12)), gofakeit.Number(1, 28), 0, 0, 0, 0, time.UTC)
}

func fakerSwedishNumber() string {
	digits := withLuhnCheck(fakerIDDate().Format("060102") + fmt.Sprintf("%03d", gofakeit.Number(1, 999)))
	return digits[:6] + "-" + digits[6:]
}

func fakerSouthAfricanNumber() string {
	return withLuhnCheck(fakerIDDate().Format("060102") + gofakeit.DigitN(4) + gofakeit.RandomString([]string{"08", "18"}))
}

func idWeightedSum(body string, weights ...int) int {
	sum := 0
	for i, d := range body {
		sum += int(d-'0') * weights[i]
	}
	return sum
}

func idMod11(body string, weights ...int) string {
	return body + strconv.Itoa((11-idWeightedSum(body, weights...)%11)%11%10)
}

func fakerNIF() string {
	return idMod11(gofakeit.RandomString([]string{"1", "2", "3", "5", "6", "8"})+gofakeit.DigitN(7), 9, 8, 7, 6, 5, 4, 3, 2)
}

func fakerCPF() string {
	body := gofakeit.DigitN(9)
	if strings.Count(body, body[:1]) == 9 {
		body = body[:8] + strconv.Itoa((int(body[0]-'0')+1)%10)
	}
	body = idMod11(body, 10, 9, 8, 7, 6, 5, 4, 3, 2)
	s := idMod11(body, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2)
	return s[:3] + "." + s[3:6] + "." + s[6:9] + "-" + s[9:]
}

func fakerCNPJ() string {
	body := idMod11(gofakeit.DigitN(8)+"0001", 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2)
	s := idMod11(body, 6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2)
	return s[:2] + "." + s[2:5] + "." + s[5:8] + "/" + s[8:12] + "-" + s[12:]
}

func fakerSingaporeNumber(prefix string) func() string {
	return func() string {
		digits := gofakeit.DigitN(7)
		sum := idWeightedSum(digits, 2, 7, 6, 5, 4, 3, 2)
		if prefix == "T" || prefix == "G" {
			sum += 4
		}
		letters := "JZIHGFEDCBA"
		if prefix == "F" || prefix == "G" {
			letters = "XWUTRQPNMLK"
		}
		return prefix + digits + string(letters[sum%11])
	}
}

func fakerChineseNumber() string {
	district := gofakeit.RandomString([]string{"110101", "110102", "110105", "310101", "310104", "440106"})
	body := district + fakerIDDate().Format("20060102") + fmt.Sprintf("%03d", gofakeit.Number(1, 999))
	sum := idWeightedSum(body, 7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2)
	return body + string("10X98765432"[sum%11])
}

func fakerPESEL() string {
	date := fakerIDDate()
	month := int(date.Month())
	if date.Year() >= 2000 {
		month += 20
	}
	body := fmt.Sprintf("%02d%02d%02d%s", date.Year()%100, month, date.Day(), gofakeit.DigitN(4))
	return body + strconv.Itoa((10-idWeightedSum(body, 1, 3, 7, 9, 1, 3, 7, 9, 1, 3)%10)%10)
}

func fakerCURP() string {
	date := fakerIDDate()
	suffix := gofakeit.DigitN(1)
	if date.Year() >= 2000 {
		suffix = strings.ToUpper(gofakeit.LetterN(1))
	}
	body := gofakeit.RandomString([]string{"GARC", "LOPR", "MART", "RODS"}) + date.Format("060102") +
		gofakeit.RandomString([]string{"H", "M"}) + gofakeit.RandomString([]string{"BC", "CM", "CS", "DF", "JC", "SR"}) +
		gofakeit.RandomString([]string{"RNR", "PRM", "RTS", "DRL"}) + suffix
	sum := 0
	// The CURP alphabet includes Ñ between N and O.
	for i, d := range body {
		sum += strings.IndexRune("0123456789ABCDEFGHIJKLMN_OPQRSTUVWXYZ", d) * (18 - i)
	}
	return body + strconv.Itoa((10-sum%10)%10)
}
