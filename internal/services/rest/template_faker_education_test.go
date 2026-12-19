package rest

import (
	"regexp"
	"strings"
	"testing"
)

func TestEducationFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, educationFakers, map[string]string{
		"University":       "name prefix suffix",
		"Educator":         "course campus university subjectWithNumber secondarySchool",
		"IndustrySegments": "industry sector subSector superSector",
	})
}

func assertStringFakerKeys(t *testing.T, group map[string]func() string, expected map[string]string) {
	t.Helper()
	count := 0
	for category, fields := range expected {
		for _, field := range strings.Fields(fields) {
			count++
			key := category + "." + field
			if group[key] == nil {
				t.Fatal("missing generator", key)
			}
			if value := fakerHTTPValue(t, key); strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n") {
				t.Errorf("%s generated %q", key, value)
			}
		}
	}
	if count != len(group) {
		t.Errorf("tested %d keys out of %d", count, len(group))
	}
}

func TestEducationFakerFormats(t *testing.T) {
	for key, pattern := range map[string]string{
		"University.name":            `^.+ (College|University|Institute of Technology|Polytechnic|School of Arts)$`,
		"Educator.university":        `^.+ (College|University|Institute of Technology|Polytechnic|School of Arts)$`,
		"Educator.secondarySchool":   `^.+ (School|Academy)$`,
		"Educator.campus":            `^.+ Campus$`,
		"Educator.subjectWithNumber": `^[A-Za-z ]+ [1-4][0-9]{2}$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 100 {
			if got := educationFakers[key](); !re.MatchString(got) {
				t.Fatalf("%s generated %q", key, got)
			}
		}
	}
}
