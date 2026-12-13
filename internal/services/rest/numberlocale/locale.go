// Package numberlocale implements the decimal formats used in mock templates.
package numberlocale

import (
	_ "embed"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/language"
)

//go:generate java -Dfile.encoding=UTF-8 -Djava.locale.providers=CLDR Generate.java
//go:embed locales.tsv
var localeTable string

type symbols struct {
	decimalPattern, percentPattern, currencyPattern                                         string
	zero                                                                                    rune
	point, group, minus, percent, permille, currency, iso, moneyPoint, moneyGroup, exponent string
}

var locales = func() map[string]*symbols {
	all := make(map[string]*symbols)
	for _, row := range strings.Split(strings.TrimSuffix(localeTable, "\n"), "\n") {
		f := strings.Split(strings.TrimSuffix(row, "\r"), "\t")
		zero, _ := utf8.DecodeRuneInString(f[4])
		data := &symbols{f[1], f[2], f[3], zero, f[5], f[6], f[7], f[8], f[9], f[10], f[11], f[12], f[13], f[14]}
		for _, tag := range strings.Fields(f[0]) {
			all[strings.ToLower(tag)] = data
		}
	}
	return all
}()

func lookup(locale string) (*symbols, error) {
	if locale == "" {
		return locales["en-us"], nil
	}
	if len(locale) > 128 {
		return nil, errors.New("invalid number locale")
	}
	key := strings.ToLower(strings.ReplaceAll(locale, "_", "-"))
	if s := locales[key]; s != nil {
		return s, nil
	}
	tag, err := language.Parse(key)
	if err != nil {
		return nil, errors.New("invalid number locale")
	}
	for {
		if s := locales[strings.ToLower(tag.String())]; s != nil {
			return s, nil
		}
		if tag == language.Und {
			return locales["und"], nil
		}
		tag = tag.Parent()
	}
}
