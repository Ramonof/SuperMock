package models

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// The existing English (US) formatter starts weeks on Sunday.
// Week 1 contains January 1, including days from the preceding December.
func templateWeekOfYear(t time.Time) (year, week int) {
	year = t.Year()
	start := time.Date(year, 1, 1, 0, 0, 0, 0, t.Location())
	week = (t.YearDay()-1+int(start.Weekday()))/7 + 1
	if t.Month() == time.December && t.Day()+6-int(t.Weekday()) > 31 {
		return year + 1, 1
	}
	return year, week
}

type templateWeekDate struct {
	year, number int
	weekday      time.Weekday // -1 when absent
}

func (w *templateWeekDate) setNumber(field byte, n int) error {
	slot, maxValue := &w.number, 53
	if field == 'Y' {
		slot, maxValue = &w.year, 9999
	}
	if n < 1 || n > maxValue || (*slot != 0 && *slot != n) {
		return errors.New("invalid or conflicting week date field")
	}
	*slot = n
	return nil
}

func (w *templateWeekDate) setWeekday(day time.Weekday) error {
	if w.weekday != -1 && w.weekday != day {
		return errors.New("conflicting weekdays")
	}
	w.weekday = day
	return nil
}

func parseEnglishWeekday(value string, long, foldCase bool) (time.Weekday, error) {
	for day := time.Sunday; day <= time.Saturday; day++ {
		name := day.String()
		if !long {
			name = name[:3]
		}
		if name == value || (foldCase && strings.EqualFold(name, value)) {
			return day, nil
		}
	}
	return 0, errors.New("invalid weekday")
}

func (w templateWeekDate) infer(fields map[string]string) (time.Time, error) {
	year := w.year
	if year == 0 && w.number != 0 {
		year, _ = strconv.Atoi(fields["2006"])
	}
	if year == 0 {
		return time.Time{}, errors.New("incomplete calendar date")
	}
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	week := max(w.number, 1)
	day := max(w.weekday, time.Sunday)
	date := start.AddDate(0, 0, 7*(week-1)+int(day)-int(start.Weekday()))
	if date.Year() < 1 || date.Year() > 9999 {
		return time.Time{}, errors.New("week date outside calendar range")
	}
	for layout, want := range fields {
		switch layout {
		case "2006", "1", "2", "002":
			if strings.TrimLeft(date.Format(layout), "0") != want {
				return time.Time{}, errors.New("week date conflicts with calendar date")
			}
		}
	}
	return date, nil
}

func (w templateWeekDate) validate(t time.Time) error {
	if w.weekday != -1 && t.Weekday() != w.weekday {
		return errors.New("weekday does not match calendar date")
	}
	if w.year != 0 || w.number != 0 {
		year, week := templateWeekOfYear(t)
		if (w.year != 0 && w.year != year) || (w.number != 0 && w.number != week) {
			return errors.New("week does not match calendar date")
		}
	}
	return nil
}
