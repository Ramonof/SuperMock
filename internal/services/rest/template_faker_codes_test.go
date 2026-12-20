package rest

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func TestCodeFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, codeFakers, map[string]string{"Code": "isbnGs1 isbnGroup isbn10 isbn13 imei ean8 gtin8 gtin13 ean13 isbnRegistrant"})
	if withGTINCheck("400638133393") != "4006381333931" || withGTINCheck("9638507") != "96385074" || withLuhnCheck("49015420323751") != "490154203237518" {
		t.Fatal("invalid known check digits")
	}
	for key, size := range map[string]int{"Barcode.ean8": 8, "Barcode.gtin8": 8, "Barcode.ean13": 13, "Barcode.gtin13": 13, "Barcode.gtin12": 12, "Barcode.gtin14": 14, "Code.ean8": 8, "Code.gtin8": 8, "Code.gtin13": 13, "Code.ean13": 13, "Code.isbn13": 13} {
		gen, err := templateFaker(key)
		if err != nil {
			t.Fatal(err)
		}
		for range 40 {
			v, n := gen()
			_, numeric := v.(json.Number)
			if numeric != strings.HasPrefix(key, "Barcode.") || n != size {
				t.Fatalf("%s: %T %v (%d)", key, v, v, n)
			}
			s := fakerHTTPValue(t, key)
			sum := 0
			for i, d := range s {
				if d < '0' || d > '9' {
					t.Fatal(s)
				}
				sum += int(d-'0') * (1 + 2*((size-i-1)%2))
			}
			if len(s) != size || sum%10 != 0 || key == "Code.isbn13" && s[:3] != "978" && s[:3] != "979" {
				t.Errorf("%s: %s", key, s)
			}
		}
	}
}

func TestFakerISBNAndIMEI(t *testing.T) {
	reg := regexp.MustCompile(`^[0-9]{2,7}-[0-9]{1,6}$`)
	for range 100 {
		if r := fakerISBNRegistrant(); len(r) != 9 || !reg.MatchString(r) {
			t.Fatal(r)
		}
		isbn := fakerISBN10()
		sum := 0
		for i, d := range isbn {
			v := int(d - '0')
			if i == 9 && d == 'X' {
				v = 10
			}
			sum += (i + 1) * v
		}
		if len(isbn) != 10 || sum%11 != 0 {
			t.Fatal(isbn)
		}
		imei := codeFakers["Code.imei"]()
		sum = 0
		for i, d := range imei {
			n := int(d-'0') * (i%2 + 1)
			sum += n/10 + n%10
		}
		if len(imei) != 15 || sum%10 != 0 {
			t.Fatal(imei)
		}
	}
}
