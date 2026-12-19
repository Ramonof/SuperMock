package datelocale

import "time"

func (l *Locale) FirstDay() time.Weekday {
	if l == nil {
		return time.Sunday
	}
	return l.first
}

func (l *Locale) MinimumDays() int {
	if l == nil {
		return 1
	}
	return l.minimum
}

// firstWeek returns a UTC calendar date, independent of local DST changes.
func (l *Locale) firstWeek(year int, month time.Month) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	back := int(first.Weekday()-l.FirstDay()+7) % 7
	if 7-back < l.MinimumDays() {
		back -= 7
	}
	return first.AddDate(0, 0, -back)
}

func (l *Locale) ResolveWeek(year int, month time.Month, week int, day time.Weekday) time.Time {
	offset := int(day-l.FirstDay()+7) % 7
	return l.firstWeek(year, month).AddDate(0, 0, (week-1)*7+offset)
}

func (l *Locale) WeeksInYear(year int) int {
	return int(l.firstWeek(year+1, 1).Sub(l.firstWeek(year, 1)) / (7 * 24 * time.Hour))
}

func (l *Locale) Week(t time.Time) (int, int) {
	year, m, d := t.Date()
	date := time.Date(year, m, d, 0, 0, 0, 0, time.UTC)
	first := l.firstWeek(year, 1)
	if date.Before(first) {
		return year - 1, l.WeeksInYear(year - 1)
	}
	if m == time.December && !date.Before(l.firstWeek(year+1, 1)) {
		return year + 1, 1
	}
	return year, 1 + int(date.Sub(first)/(7*24*time.Hour))
}

func (l *Locale) MonthWeek(t time.Time) int {
	y, m, d := t.Date()
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	first := l.firstWeek(y, m)
	if date.Before(first) {
		return 0
	}
	return 1 + int(date.Sub(first)/(7*24*time.Hour))
}
