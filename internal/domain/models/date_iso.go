package models

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// ISO_ZONED_DATE_TIME requires an offset before an optional zone ID.
// Validate the offset separately: time.Parse normalizes some illegal offsets.
const isoOffset = `[+-][0-9]{2}(?::[0-9]{2}(?::[0-9]{2})?)?`

const isoRegion = `[A-Za-z][A-Za-z0-9_+-]*(?:/[A-Za-z0-9_+-]+)*`

var isoDateTime = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[Tt]` +
	`(\d{2}:\d{2}(?::\d{2}(?:\.\d{0,9})?)?)` +
	`(?:([Zz]|` + isoOffset + `)(?:\[(` + isoOffset + `|` + isoRegion + `)\])?)?$`)

func parseISODateTime(value string) (time.Time, bool, error) {
	if len(value) > 256 {
		return time.Time{}, false, errors.New("ISO date/time too long")
	}
	parts := isoDateTime.FindStringSubmatch(value)
	if parts == nil {
		return time.Time{}, false, errors.New("invalid ISO date/time")
	}
	clock := strings.TrimSuffix(parts[2], ".")
	if len(clock) == 5 {
		clock += ":00"
	}
	wall, err := time.Parse(time.DateTime, parts[1]+" "+clock)
	if err != nil || parts[3] == "" {
		return wall, false, err
	}
	offset, err := isoLocation(parts[3])
	if err != nil {
		return time.Time{}, false, err
	}
	// The offset identifies the instant, including the two occurrences of a
	// time in a DST overlap. A region changes only the wall clock used later.
	instant := wallClock(wall, offset)
	if parts[4] != "" {
		region, err := isoLocation(parts[4])
		if err != nil {
			return time.Time{}, false, err
		}
		instant = instant.In(region)
	}
	return instant, true, nil
}

// Both callers validate numeric syntax in isoDateTime before dateZoneOffset.
func isoLocation(name string) (*time.Location, error) {
	switch name {
	case "Z", "z":
		return time.UTC, nil
	case "Local":
		return nil, errors.New("expected an IANA zone ID")
	}
	if name[0] != '+' && name[0] != '-' {
		return time.LoadLocation(name)
	}
	offset, err := dateZoneOffset(name)
	if err != nil {
		return nil, err
	}
	if offset == 0 {
		return time.UTC, nil
	}
	return time.FixedZone("", offset), nil
}
