package datelocale

import (
	"regexp"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestZoneCoverage(t *testing.T) {
	profiles := zoneProfiles()
	if len(profiles) != len(locales) {
		t.Fatalf("zone profiles cover %d of %d locale tags", len(profiles), len(locales))
	}
	seen := map[*zoneProfile]bool{}
	for tag, l := range locales {
		if l.zones == nil {
			t.Fatal("missing zone profile", tag)
		}
		p := l.zones()
		if seen[p] {
			continue
		}
		seen[p] = true
		ids := map[string]bool{}
		for key, labels := range p.byZone {
			if labels.short == "" || labels.long == "" || key.offset < -12*3600 || key.offset > 14*3600 {
				t.Fatal(tag, key, labels)
			}
			ids[key.id] = true
		}
		if !ids["UTC"] || len(ids) < 600 {
			t.Fatal(tag, len(ids))
		}
	}
}

func TestRegionalZoneNamesAndOffsetChanges(t *testing.T) {
	for _, tc := range []struct {
		tag, zone, utc, short, long string
	}{
		{"fr-FR", "America/Cayenne", "2024-05-01T12:00:00Z", "UTC−03:00", "heure de la Guyane française"},
		{"fr-GF", "America/Cayenne", "2024-05-01T12:00:00Z", "GFT", "heure de la Guyane française"},
		{"de", "Europe/Berlin", "2024-10-27T00:30:00Z", "MESZ", "Mitteleuropäische Sommerzeit"},
		{"de", "Europe/Berlin", "2024-10-27T01:30:00Z", "MEZ", "Mitteleuropäische Normalzeit"},
		{"fr", "Australia/Lord_Howe", "2024-01-01T12:00:00Z", "UTC+11:00", "heure d’été de Lord Howe"},
		{"fr", "Australia/Lord_Howe", "2024-07-01T12:00:00Z", "UTC+10:30", "heure normale de Lord Howe"},
		{"ru", "Europe/Moscow", "2013-01-01T12:00:00Z", "GMT+04:00", "GMT+04:00"},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		instant, err := time.Parse(time.RFC3339, tc.utc)
		if err != nil {
			t.Fatal(err)
		}
		l, err := Lookup(tc.tag)
		if err != nil {
			t.Fatal(err)
		}
		day := instant.In(loc)
		if short, long := l.ZoneName(day, 3), l.ZoneName(day, 4); short != tc.short || long != tc.long {
			t.Errorf("%+v: got %q / %q", tc, short, long)
		}
	}
}

func TestZoneProfileConcurrentFirstUse(t *testing.T) {
	load := zoneProfiles()["de-DE"]
	var wg sync.WaitGroup
	got := make([]*zoneProfile, 32)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = load()
		}()
	}
	wg.Wait()
	for _, p := range got {
		if p == nil || p != got[0] {
			t.Fatal("expected a single shared profile")
		}
	}
}

func TestEveryZoneLabelParsesWithItsZoneAndOffset(t *testing.T) {
	seen := map[*zoneProfile]bool{}
	for tag, l := range locales {
		p := l.zones()
		if seen[p] {
			continue
		}
		seen[p] = true
		pattern, err := regexp.Compile("^" + l.ZonePattern() + "$")
		if err != nil || pattern.NumSubexp() != 0 {
			t.Fatal(tag, err)
		}
		for key, names := range p.byZone {
			for _, label := range []string{names.short, names.long} {
				if !pattern.MatchString(label) || !l.HasZoneLabel(label) {
					t.Fatalf("%s missing label %q for %v", tag, label, key)
				}
				offset, err := l.ResolveZone([]string{label}, key.id, &key.offset)
				if err != nil || offset != key.offset {
					t.Fatal(tag, key, label, offset, err)
				}
			}
		}
	}
}
