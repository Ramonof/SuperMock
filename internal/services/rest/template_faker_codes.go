package rest

import (
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

var codeFakers = map[string]func() string{
	"Code.gtin8": fakerGTIN8, "Code.ean8": fakerGTIN8,
	"Code.gtin13": fakerGTIN13, "Code.ean13": fakerGTIN13,
	"Code.isbnGs1": fakerISBNPrefix, "Code.isbnGroup": fakerISBNGroup,
	"Code.isbnRegistrant": fakerISBNRegistrant,
	"Code.isbn10":         fakerISBN10,
	"Code.isbn13":         func() string { return withGTINCheck(fakerISBNPrefix() + fakerISBNBody()) },
	"Code.imei": func() string {
		prefix := gofakeit.RandomString([]string{"01", "10", "30", "33", "35", "44", "45", "49", "50", "51", "52", "53", "54", "86", "91", "98", "99"})
		return withLuhnCheck(prefix + gofakeit.DigitN(12))
	},
}

var fakerISBNPrefix = fakerChoice("978", "979")
var fakerISBNGroup = fakerChoice("0", "1")

func fakerISBNRegistrant() string {
	// Group 0/1 registrant and publication identifiers share eight digits.
	bounds := [][2]int{{0, 19}, {200, 699}, {7000, 8499}, {85000, 89999}, {900000, 949999}, {9500000, 9999999}}
	i := gofakeit.Number(0, len(bounds)-1)
	reg := strconv.Itoa(gofakeit.Number(bounds[i][0], bounds[i][1]))
	if len(reg) == 1 {
		reg = "0" + reg
	}
	return reg + "-" + gofakeit.DigitN(uint(8-len(reg)))
}

func fakerISBNBody() string {
	return fakerISBNGroup() + strings.ReplaceAll(fakerISBNRegistrant(), "-", "")
}

func fakerISBN10() string {
	body := fakerISBNBody()
	sum := 0
	for i, d := range body {
		sum += (10 - i) * int(d-'0')
	}
	return body + string("0123456789X"[(11-sum%11)%11])
}

func withGTINCheck(body string) string {
	sum, weight := 0, 3
	for i := len(body) - 1; i >= 0; i-- {
		sum += int(body[i]-'0') * weight
		weight = 4 - weight
	}
	return body + strconv.Itoa((10-sum%10)%10)
}

func withLuhnCheck(body string) string {
	sum := 0
	for i := len(body) - 1; i >= 0; i-- {
		d := int(body[i] - '0')
		if (len(body)-i)%2 == 1 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return body + strconv.Itoa((10-sum%10)%10)
}

func fakerGTIN8() string  { return withGTINCheck(gofakeit.DigitN(7)) }
func fakerGTIN13() string { return withGTINCheck(gofakeit.DigitN(12)) }

// Barcode fields are JSON numbers, so their first digit cannot be zero.
func fakerBarcode(length int) func() int64 {
	return func() int64 {
		body := strconv.Itoa(gofakeit.Number(1, 9)) + gofakeit.DigitN(uint(length-2))
		value, _ := strconv.ParseInt(withGTINCheck(body), 10, 64)
		return value
	}
}
