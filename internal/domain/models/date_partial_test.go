package models

import "testing"

var partialMatches = []dateMatchExample{
	{"UTC", "2024", "2024-01-01T00:00", "", true},
	{"UTC", "2024-02", "2024-02-01T00:00", "", true},
	{"UTC", "2024-02", "2024-02-29", "", false},
	{"UTC", "2024-01-01", "2024", "", true},
	{"UTC", "2024-02-01", "2024-02", "", true},
	{"UTC", "2024-02-01", "2024-2", "", false},
	{"UTC", "2024-01-01", "2024-13", "", false},
	{"America/New_York", "2024-02-01T05:00Z", "2024-02", "", true},
	{"UTC", "2024-01-01", "24", "yy", true},
	{"UTC", "2024-01-01", "2024", "uuuu", true},
	{"UTC", "2024-01-01", "2024", "yyyy[-MM[-dd]]", true},
	{"UTC", "2024-02-01", "2024-02", "yyyy[-MM[-dd]]", true},
	{"UTC", "2024-02-29", "2024-02-29", "yyyy[-MM[-dd]]", true},
	{"UTC", "2024-02-01", "Feb 2024", "MMM yyyy", true},
	{"UTC", "2024-02-01", "02/2024", "MM/yyyy", true},
	{"UTC", "2024-02-01", "2024-02 21:00 +04:00", "yyyy-MM HH:mm XXX", true},
	{"UTC", "2024-02-01", "2024-02", "yyyy-MM-dd", false},
	{"UTC", "2024-01-01", "12:00", "HH:mm", false},
}

func TestPartialDateMatches(t *testing.T)         { checkDateMatches(t, partialMatches) }
func TestWireMockPartialDateMatches(t *testing.T) { checkDateReference(t, partialMatches) }
func TestInvalidPartialDateMatches(t *testing.T) {
	for _, s := range []string{"202", "20240", "2024-", "2024-00", "2024-13", "2024-1", "2024Z", "2024-02Z", "2024-02-30"} {
		if _, err := compileDate(nil, nil, &s, "", "", DateAdjustment{}); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, format := range []string{"yyyy-MM", "uuuu[-MM]"} {
		expected := "2024-01-01"
		rule, err := compileDate(nil, nil, &expected, format, "", DateAdjustment{})
		if err != nil || rule.matches("2024-13") {
			t.Errorf("invalid month for %s: %v", format, err)
		}
	}
}
