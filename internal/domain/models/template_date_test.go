package models

import (
	"testing"
	"time"
)

func TestTemplateDateCalendarFields(t *testing.T) {
	date := time.Date(2023, 12, 31, 0, 7, 8, 9000000, time.FixedZone("NPT", 5*3600+45*60))
	for _, tc := range []struct{ format, want string }{
		{"G yyyy YY ww W F DDD u EEEE", "AD 2023 24 01 6 5 365 7 Sunday"},
		{"MM/dd/yy 'at' kk:K h:mm:ss.SSS a", "12/31/23 at 24:0 12:07:08.009 AM"},
		{"z Z X XX XXX 'o''clock'", "NPT +0545 +05 +0545 +05:45 o'clock"},
	} {
		got, err := FormatTemplateDate(date, tc.format)
		if err != nil || got != tc.want {
			t.Fatalf("%s: %q want %q, %v", tc.format, got, tc.want, err)
		}
	}
}
