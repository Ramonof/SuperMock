package models

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"SuperStub/internal/domain/models/datelocale"
)

// Fixed English names follow the US locale. Match both the abbreviation and
// offset when formatting, since e.g. CST is also used for China Standard Time.
type dateZoneName struct {
	short, long string
	minutes     int
}

var dateZoneNames = []dateZoneName{
	{"UTC", "Coordinated Universal Time", 0},
	{"GMT", "Greenwich Mean Time", 0},
	{"PST", "Pacific Standard Time", -480},
	{"PDT", "Pacific Daylight Time", -420},
	{"MST", "Mountain Standard Time", -420},
	{"MDT", "Mountain Daylight Time", -360},
	{"CST", "Central Standard Time", -360},
	{"CDT", "Central Daylight Time", -300},
	{"EST", "Eastern Standard Time", -300},
	{"EDT", "Eastern Daylight Time", -240},
	{"AKST", "Alaska Standard Time", -540},
	{"AKDT", "Alaska Daylight Time", -480},
	{"HST", "Hawaii Standard Time", -600},
	{"BST", "British Summer Time", 60},
	{"CET", "Central European Standard Time", 60},
	{"CEST", "Central European Summer Time", 120},
	{"EET", "Eastern European Standard Time", 120},
	{"EEST", "Eastern European Summer Time", 180},
	{"MSK", "Moscow Standard Time", 180},
	{"IST", "India Standard Time", 330},
	{"JST", "Japan Standard Time", 540},
	{"AEST", "Australian Eastern Standard Time", 600},
	{"AEDT", "Australian Eastern Daylight Time", 660},
}

// Keep the grammar bounded even for a pattern with many adjacent zone fields.
const dateZoneExpression = `(?i:GMT[+-][0-9]{1,2}:[0-9]{2}|[+-][0-9]{4}|[a-z]+(?: [a-z]+){0,3})`

// Only ASCII GMT offsets use the numeric parser. Localized digits and
// separators are matched literally against their profile's CLDR labels.
var asciiGMTOffset = regexp.MustCompile(`(?i)^GMT[+-][0-9]{1,2}:[0-9]{2}$`)

func namedDateOffset(value string) (int, error) {
	for _, zone := range dateZoneNames {
		if strings.EqualFold(value, zone.short) || strings.EqualFold(value, zone.long) {
			return zone.minutes * 60, nil
		}
	}
	if asciiGMTOffset.MatchString(value) {
		value = value[3:]
		if len(value) == 5 {
			value = value[:1] + "0" + value[1:]
		}
	}
	if len(value) >= 5 && (value[0] == '+' || value[0] == '-') {
		return dateZoneOffset(value)
	}
	return 0, errors.New("unknown time zone name")
}

func formatDateZone(t time.Time, width int) string {
	if width >= 4 && strings.Contains(t.Location().String(), "/") {
		english, _ := datelocale.Lookup("")
		return english.ZoneName(t, width)
	}
	name, offset := t.Zone()
	if width < 4 && name != "" && name[0] != '+' && name[0] != '-' {
		for _, zone := range dateZoneNames {
			if name == zone.short && offset != zone.minutes*60 {
				return "GMT" + t.Format("-07:00")
			}
		}
		return name
	}
	for _, zone := range dateZoneNames {
		if name == zone.short && offset == zone.minutes*60 {
			return zone.long
		}
	}
	return "GMT" + t.Format("-07:00")
}
