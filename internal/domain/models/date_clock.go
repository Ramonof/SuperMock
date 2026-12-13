package models

import (
	"errors"
	"strconv"
)

type dateClock struct {
	hour24, hour12 int // -1 when absent
	period         string
}

func (c *dateClock) set(field byte, value string) error {
	if field == 'a' {
		if c.period != "" && c.period != value {
			return errors.New("conflicting AM/PM markers")
		}
		c.period = value
		return nil
	}
	n, _ := strconv.Atoi(value)
	slot := &c.hour24
	switch field {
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
	if *slot >= 0 && *slot != n {
		return errors.New("conflicting clock hours")
	}
	*slot = n
	return nil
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
