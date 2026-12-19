package models

import (
	"testing"
	"time"

	"SuperStub/internal/domain/models/datelocale"
)

func TestLocalizedDateRoundTrip(t *testing.T) {
	day := time.Date(2024, 2, 29, 23, 17, 0, 0, time.UTC)
	for _, tag := range []string{"ru-RU", "fr_FR", "es", "en-US", "ar-EG", "zh-CN", "fi-FI", "ja", "pl", "de", "pt-BR", "hi-IN", "ko"} {
		l, err := datelocale.Lookup(tag)
		if err != nil {
			t.Fatal(err)
		}
		for _, pattern := range []string{"EEE d MMM yyyy h:mm a", "EEEE d MMMM y HH:mm XXX", "EEEE d LLLL yyyy HH:mm G", "'Feb' LLL dd yyyy HH:mm", "yyyy MMMM MM dd HH:mm"} {
			text, err := FormatTemplateDateLocale(day, pattern, l)
			if err != nil {
				t.Fatal(tag, pattern, err)
			}
			parser, err := NewLocalizedDateParser(pattern, l)
			if err != nil {
				t.Fatal(tag, pattern, err)
			}
			got, err := parser.Parse(text)
			if err != nil || !got.Equal(day) {
				t.Errorf("%s %q got %v, %v", tag, text, got, err)
			}
		}
	}
}

func TestLocalizedDateValidation(t *testing.T) {
	fr, _ := datelocale.Lookup("fr")
	parser, err := NewLocalizedDateParser("EEE d MMM MM yyyy", fr)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"jeu. 29 févrX 02 2024", "jeu. 29 févr. 03 2024", "ven. 29 févr. 02 2024", "Thu 29 Feb 02 2024", "jeu. 29 févr. 02 2023"} {
		if _, err := parser.Parse(bad); err == nil {
			t.Error(bad)
		}
	}
	if got, err := parser.Parse("JEU. 29 FÉVR. 02 2024"); err != nil || got.Format(time.DateOnly) != "2024-02-29" {
		t.Fatal(got, err)
	}
}

func TestLocalizedWeekParsing(t *testing.T) {
	for _, tc := range []struct {
		tag, pattern, value, want string
		template                  bool
	}{
		{"en-US", "YYYY-ww-e", "2021-01-1", "2020-12-27", false},
		{"de-DE", "YYYY-ww-e", "2021-01-1", "2021-01-04", false},
		{"de-DE", "YYYY-ww-eee", "2020-53-Fr.", "2021-01-01", false},
		{"en-GB", "YYYY-ww-e", "2021-53-7", "2022-01-02", false},
		{"fr-FR", "yyyy-MM-W EEEE", "2021-01-0 vendredi", "2021-01-01", true},
		{"fr-FR", "YYYY ww EEEE", "2020 53 vendredi", "2021-01-01", true},
		{"ar-EG", "YYYY-ww-e", "2021-01-1", "2020-12-26", false},
	} {
		locale, _ := datelocale.Lookup(tc.tag)
		p, err := compileLocalePattern(tc.pattern, tc.template, locale)
		if err != nil {
			t.Fatal(err)
		}
		day, _, err := p.parse(tc.value)
		if err != nil || day.Format(time.DateOnly) != tc.want {
			t.Fatal(tc, day, err)
		}
		if tc.template {
			if got, err := FormatTemplateDateLocale(day, tc.pattern, locale); err != nil || got != tc.value {
				t.Fatal(tc, got, err)
			}
		}
	}
}

func TestLocalizedMatcherEraWidths(t *testing.T) {
	for _, tc := range []struct{ tag, pattern, value, invalid string }{
		{"fr-FR", "GGGG yyyy-MM-dd", "après Jésus-Christ 2024-02-29", "Anno Domini 2024-02-29"},
		{"ru-RU", "yyyy-MM-dd GGGGG", "2024-02-29 н.э.", "2024-02-29 н. э."},
		{"ja-JP", "GGGG yyyy-MM-dd", "西暦 2024-02-29", "AD 2024-02-29"},
		{"en-US", "GGGGG yyyy-MM-dd", "A 2024-02-29", "AD 2024-02-29"},
	} {
		expected := "2024-02-29"
		rule, err := compileDate(nil, nil, &expected, tc.pattern, tc.tag, DateAdjustment{})
		if err != nil || !rule.matches(tc.value) || rule.matches(tc.invalid) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	ru, _ := datelocale.Lookup("ru-RU")
	p, err := compileLocalePattern("GGGG yyyy-MM-dd GGGGG", false, ru)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := p.parse("до Рождества Христова 0044-03-15 до н.э."); err != nil || got.Year() != -43 {
		t.Fatal(got, err)
	}
	if _, _, err := p.parse("до Рождества Христова 0044-03-15 н.э."); err == nil {
		t.Fatal("accepted conflicting eras")
	}
}

func TestLocalizedTemplateKeepsShortEraForAllWidths(t *testing.T) {
	fr, _ := datelocale.Lookup("fr-FR")
	day := time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)
	for _, pattern := range []string{"G yyyy-MM-dd", "GGGG yyyy-MM-dd", "GGGGG yyyy-MM-dd"} {
		value, err := FormatTemplateDateLocale(day, pattern, fr)
		if err != nil || value != "ap. J.-C. 2024-02-29" {
			t.Fatal(value, err)
		}
		p, err := NewLocalizedDateParser(pattern, fr)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.Parse(value); err != nil || !got.Equal(day) {
			t.Fatal(got, err)
		}
	}
}
