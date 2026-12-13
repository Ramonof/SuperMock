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
	year, number          int
	monthWeek, occurrence int
	weekday               time.Weekday // -1 when absent
}

func (w *templateWeekDate) setNumber(field byte, n int, template bool) error {
	slot, maxValue := &w.number, 53
	minValue, unset := 1, 0
	switch field {
	case 'Y':
		slot, maxValue = &w.year, 9999
	case 'W':
		slot, maxValue = &w.monthWeek, 6
		unset = -1
		if !template {
			minValue = 0
		}
	case 'F':
		slot, maxValue = &w.occurrence, 5
	}
	if n < minValue || n > maxValue || (*slot != unset && *slot != n) {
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
	// SimpleDateFormat clears its Gregorian calendar before each parse.
	// Missing calendar fields default to 1970, January, and the first day.
	year := dateFieldOr(fields, "2006", 1970)
	month := dateFieldOr(fields, "1", 1)
	if year < 1 || month < 1 || month > 12 {
		return time.Time{}, errors.New("invalid calendar year or month")
	}
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	weekday := max(w.weekday, time.Sunday)
	offset := int(weekday - first.Weekday())
	var date time.Time
	switch {
	case w.monthWeek >= 0:
		date = first.AddDate(0, 0, 7*(w.monthWeek-1)+offset)
	case w.occurrence != 0:
		date = first.AddDate(0, 0, 7*(w.occurrence-1)+(offset+7)%7)
	case w.year != 0 || w.number != 0:
		weekYear := w.year
		if weekYear == 0 {
			weekYear = year
		}
		start := time.Date(weekYear, 1, 1, 0, 0, 0, 0, time.UTC)
		date = start.AddDate(0, 0, 7*(max(w.number, 1)-1)+int(weekday-start.Weekday()))
	case fields["002"] != "":
		date = time.Date(year, 1, dateFieldOr(fields, "002", 1), 0, 0, 0, 0, time.UTC)
	case w.weekday >= 0 && fields["2"] == "":
		date = first.AddDate(0, 0, (offset+7)%7)
	default:
		date = first.AddDate(0, 0, dateFieldOr(fields, "2", 1)-1)
	}
	if (w.monthWeek >= 0 || w.occurrence != 0) && date.Month() != first.Month() {
		return time.Time{}, errors.New("weekday outside month")
	}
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

// DateTimeFormatter resolves localized week fields independently of calendar
// dates. Its default resolver maps week 53 to the year's last week and can
// resolve a week of month into either neighboring month.
func (w *templateWeekDate) resolveMatcher(fields map[string]string) (time.Time, error) {
	if w.weekday < 0 {
		return time.Time{}, errors.New("incomplete calendar date")
	}
	if w.year != 0 && w.number != 0 {
		if w.number == 53 {
			// The Saturday before next year's week 1 ends this week-year.
			jan := time.Date(w.year+1, 1, 1, 0, 0, 0, 0, time.UTC)
			_, last := templateWeekOfYear(jan.AddDate(0, 0, -int(jan.Weekday())-1))
			w.number = last
		}
		basis := *w
		basis.monthWeek = -1
		return basis.infer(fields)
	}
	year := dateFieldOr(fields, "2006", 0)
	month := dateFieldOr(fields, "1", 0)
	if w.monthWeek < 0 || year < 1 || month < 1 || month > 12 {
		return time.Time{}, errors.New("incomplete calendar date")
	}
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	date := first.AddDate(0, 0, 7*(w.monthWeek-1)+int(w.weekday-first.Weekday()))
	// The source week belongs to the input month, even if the resulting
	// date falls outside it. Other explicit fields are still validated.
	w.monthWeek = -1
	return date, nil
}

func dateFieldOr(fields map[string]string, layout string, fallback int) int {
	if value, ok := fields[layout]; ok {
		n, _ := strconv.Atoi(value)
		return n
	}
	return fallback
}

func templateMonthWeek(t time.Time) int {
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
	return (t.Day()-1+int(first.Weekday()))/7 + 1
}

func (w templateWeekDate) validate(t time.Time) error {
	if w.weekday != -1 && t.Weekday() != w.weekday {
		return errors.New("weekday does not match calendar date")
	}
	if w.monthWeek >= 0 && w.monthWeek != templateMonthWeek(t) || w.occurrence != 0 && w.occurrence != (t.Day()-1)/7+1 {
		return errors.New("week of month does not match calendar date")
	}
	if w.year != 0 || w.number != 0 {
		year, week := templateWeekOfYear(t)
		if (w.year != 0 && w.year != year) || (w.number != 0 && w.number != week) {
			return errors.New("week does not match calendar date")
		}
	}
	return nil
}
