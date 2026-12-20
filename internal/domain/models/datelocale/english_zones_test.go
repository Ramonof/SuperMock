package datelocale

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestEnglishZoneRegionTable(t *testing.T) {
	match := regexp.MustCompile("^(?:" + EnglishZonePattern() + ")$")
	loaded := map[string]bool{}
	for row := range strings.Lines(englishZones) {
		label, id, _ := strings.Cut(strings.TrimSpace(row), "\t")
		if !match.MatchString(label) || EnglishZoneRegion(strings.ToLower(label)) != id {
			t.Errorf("invalid English zone name %q for %s", label, id)
		}
		if !loaded[id] {
			if _, err := time.LoadLocation(id); err != nil {
				t.Error(id, err)
			}
			loaded[id] = true
		}
	}
	if len(loaded) < 100 || EnglishZoneRegion("Pacific Standard Time") != "America/Los_Angeles" || EnglishZoneRegion("Unknown Time") != "" {
		t.Error("unexpected English zone coverage", len(loaded))
	}
}
