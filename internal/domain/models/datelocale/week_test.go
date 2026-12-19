package datelocale

import (
	"testing"
	"time"
)

func TestRegionalWeekCompleteGregorianCycle(t *testing.T) {
	gb, err := Lookup("en-GB")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 146097; i++ {
		year, week := gb.Week(day)
		if y, w := day.ISOWeek(); y != year || w != week {
			t.Fatal(day, year, week, y, w)
		}
		if got := gb.ResolveWeek(year, 1, week, day.Weekday()); !got.Equal(day) {
			t.Fatal(day, got)
		}
		if got := gb.ResolveWeek(day.Year(), day.Month(), gb.MonthWeek(day), day.Weekday()); !got.Equal(day) {
			t.Fatal(day, got)
		}
		day = day.AddDate(0, 0, 1)
	}
}

func TestRegionalWeekBoundaries(t *testing.T) {
	jan := time.Date(2021, 1, 1, 23, 59, 0, 0, time.FixedZone("local", -8*3600))
	for _, tc := range []struct {
		tag                   string
		first                 time.Weekday
		year, week, monthWeek int
	}{
		{"en_US", time.Sunday, 2021, 1, 1},
		{"fr-FR", time.Monday, 2020, 53, 0},
		{"de-DE", time.Monday, 2020, 53, 0},
		{"ar-EG", time.Saturday, 2021, 1, 1},
	} {
		locale, err := Lookup(tc.tag)
		if err != nil {
			t.Fatal(err)
		}
		y, w := locale.Week(jan)
		if y != tc.year || w != tc.week || locale.MonthWeek(jan) != tc.monthWeek || locale.FirstDay() != tc.first {
			t.Error(tc, y, w, locale.MonthWeek(jan), locale.FirstDay())
		}
	}
}
