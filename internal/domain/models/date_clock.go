package models

import (
	"errors"
	"strconv"
	"time"
)

type dateClock struct {
	// -1 marks fields not supplied by any part of the pattern.
	hour24, hour12 int
	minute, second int
	milli, nano    int
	period         string
}

func newDateClock() dateClock {
	return dateClock{hour24: -1, hour12: -1, minute: -1, second: -1, milli: -1, nano: -1}
}

func setClockNumber(dst *int, n int) error {
	if *dst >= 0 && *dst != n {
		return errors.New("conflicting clock fields")
	}
	*dst = n
	return nil
}

// A carries only millisecond precision. Keep that constraint separate so
// an accompanying n, N or S can supply the remaining fractional digits.
func (c *dateClock) setDayTime(field byte, value string) error {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return errors.New("invalid time of day")
	}
	if field == 'A' {
		if n >= 86400000 {
			return errors.New("millisecond of day out of range")
		}
		n *= int64(time.Millisecond)
	}
	if n >= int64(24*time.Hour) {
		return errors.New("nanosecond of day out of range")
	}
	t := time.Duration(n)
	if err := setClockNumber(&c.hour24, int(t/time.Hour)); err != nil {
		return err
	}
	if err := setClockNumber(&c.minute, int(t/time.Minute%60)); err != nil {
		return err
	}
	if err := setClockNumber(&c.second, int(t/time.Second%60)); err != nil {
		return err
	}
	if field == 'A' {
		return setClockNumber(&c.milli, int(t/time.Millisecond%1000))
	}
	return setClockNumber(&c.nano, int(t%time.Second))
}

func (c dateClock) fraction() (time.Duration, error) {
	if c.nano < 0 {
		return time.Duration(max(c.milli, 0)) * time.Millisecond, nil
	}
	if c.milli >= 0 && c.nano/1000000 != c.milli {
		return 0, errors.New("conflicting fractions of a second")
	}
	return time.Duration(c.nano), nil
}

func (c *dateClock) set(field byte, value string) error {
	if field == 'a' {
		if c.period != "" && c.period != value {
			return errors.New("conflicting AM/PM markers")
		}
		c.period = value
		return nil
	}
	if field == 'A' || field == 'N' {
		return c.setDayTime(field, value)
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return errors.New("invalid clock field")
	}
	slot := &c.hour24
	switch field {
	case 'm':
		slot = &c.minute
	case 's':
		slot = &c.second
	case 'n', 'S':
		if n >= 1000000000 {
			return errors.New("nanosecond out of range")
		}
		slot = &c.nano
	case 'k':
		if n < 1 || n > 24 {
			return errors.New("clock hour must be 1 to 24")
		}
		n %= 24
	case 'H':
		if n > 23 {
			return errors.New("hour must be 0 to 23")
		}
	case 'K':
		if n > 11 {
			return errors.New("hour within half-day must be 0 to 11")
		}
		slot = &c.hour12
	case 'h':
		if n < 1 || n > 12 {
			return errors.New("invalid 12-hour clock time")
		}
		n %= 12
		slot = &c.hour12
	}
	return setClockNumber(slot, n)
}

func (c dateClock) resolve(template bool) (int, error) {
	if c.hour12 >= 0 && c.period == "" && !template {
		return 0, errors.New("12-hour clock time requires AM or PM")
	}
	if c.hour24 >= 0 {
		if c.hour12 >= 0 && c.hour12 != c.hour24%12 || c.period != "" && (c.hour24 < 12) != (c.period == "AM") {
			return 0, errors.New("conflicting clock fields")
		}
		return c.hour24, nil
	}
	hour := max(c.hour12, 0)
	if c.period == "PM" {
		hour += 12
	}
	return hour, nil
}
