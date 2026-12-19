package models

import (
	"testing"
	"time"
)

func TestTemplateEraRoundTrips(t *testing.T) {
	for _, format := range []string{"G yyyy-MM-dd", "yyyy DDD GGGG", "EEEE, d MMM yyyy G HH:mm Z"} {
		parser, err := NewTemplateDateParser(format)
		if err != nil {
			t.Fatal(err)
		}
		for _, year := range []int{-9998, -401, -400, -399, -43, -1, 0, 1, 2024} {
			expected := time.Date(year, 3, 0, 0, 0, 0, 0, time.UTC)
			encoded, err := FormatTemplateDate(expected, format)
			if err != nil {
				t.Fatal(err)
			}
			got, err := parser.Parse(encoded)
			if err != nil || !expected.Equal(got) {
				t.Errorf("%s %q: %v want %v (%v)", format, encoded, got, expected, err)
			}
		}
	}
	parser, err := NewTemplateDateParser("G yyyy")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parser.Parse("bc 0044")
	if err != nil || got.Year() != -43 || got.YearDay() != 1 {
		t.Fatal(got, err)
	}
}

func TestMatcherDateEraAndConflicts(t *testing.T) {
	for _, tc := range []struct {
		format, value string
		year          int
	}{
		{"G yyyy-MM-dd", "BC 0001-02-29", 0},
		{"GGGG yyyy-MM-dd", "Before Christ 0044-03-15", -43},
		{"GGGG yyyy-MM-dd", "Anno Domini 2024-02-29", 2024},
		{"GGGGG yyyy-MM-dd", "B 0002-03-01", -1},
		{"uuuu-MM-dd G", "0000-03-01 BC", 0},
		{"yyyy-MM-dd[ G]", "2024-11-01", 2024},
	} {
		p, err := compileDatePattern(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := p.parse(tc.value)
		if err != nil || got.Year() != tc.year {
			t.Fatal(tc, got, err)
		}
	}
	for _, tc := range []struct{ format, value string }{
		{"G yyyy-MM-dd", "BC 0002-02-29"}, {"G yyyy-MM-dd", "AD 0000-01-01"},
		{"G yyyy-MM-dd G", "AD 2024-02-29 BC"}, {"G yyyy-MM-dd", "CE 2024-02-29"},
		{"uuuu-MM-dd G", "2024-02-29 BC"}, {"GGGG yyyy-MM-dd", "BC 0044-03-15"},
	} {
		p, err := compileDatePattern(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = p.parse(tc.value); err == nil {
			t.Fatal("accepted", tc)
		}
	}
	if _, err := compileDatePattern("GGGGGG yyyy-MM-dd"); err == nil {
		t.Fatal("accepted invalid era width")
	}
}
