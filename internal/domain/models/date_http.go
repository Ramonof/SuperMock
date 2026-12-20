package models

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// WireMock also accepts the RFC_1123_DATE_TIME forms with optional weekday
// and seconds, and numeric offsets. The HTTP layouts alone require GMT.
var internetDate = regexp.MustCompile(`(?i)^(?:([a-z]{3}), )?(\d{1,2} [a-z]{3} \d{4} \d{2}:\d{2}(?::\d{2})?) (GMT|[+-]\d{2}(?:\d{2})?)$`)

func parseHTTPDate(value string) (time.Time, error) {
	parts := internetDate.FindStringSubmatch(value)
	if parts == nil {
		// Keep accepting the obsolete RFC 850 and asctime HTTP date forms.
		return http.ParseTime(value)
	}
	layout := "2 Jan 2006 15:04"
	if strings.Count(parts[2], ":") == 2 {
		layout += ":05"
	}
	wall, err := time.Parse(layout, parts[2])
	if err != nil {
		return time.Time{}, err
	}
	if parts[1] != "" && !strings.EqualFold(parts[1], wall.Weekday().String()[:3]) {
		return time.Time{}, errors.New("weekday does not match HTTP date")
	}
	if strings.EqualFold(parts[3], "GMT") {
		return wall, nil
	}
	offset, err := dateZoneOffset(parts[3])
	if err != nil {
		return time.Time{}, err
	}
	if offset == 0 {
		return wall, nil
	}
	return wallClock(wall, time.FixedZone("", offset)), nil
}
