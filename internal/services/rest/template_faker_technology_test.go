package rest

import (
	"regexp"
	"strings"
	"testing"
)

func TestFakerTechnologyRoundTrip(t *testing.T) {
	for category, names := range map[string]string{
		"App":                 "name version author",
		"Computer":            "type platform linux macos windows operatingSystem",
		"File":                "fileName extension mimeType",
		"ProgrammingLanguage": "name creator",
		"Hacker":              "noun ingverb adjective verb abbreviation",
	} {
		for _, name := range strings.Fields(names) {
			key := category + "." + name
			got := fakerHTTPValue(t, key)
			if strings.TrimSpace(got) == "" || strings.ContainsAny(got, "\x00\r\n") {
				t.Errorf("%s: %q", key, got)
			}
			pattern := map[string]string{
				"App.version":      `^\d+\.\d+\.\d+$`,
				"File.fileName":    `^[a-z]{10}\.[^\\/]+$`,
				"File.mimeType":    `^[^\s/]+/[^\s/]+$`,
				"Computer.windows": `^Windows `,
				"Computer.macos":   `^macOS `,
			}[key]
			if pattern != "" && !regexp.MustCompile(pattern).MatchString(got) {
				t.Errorf("%s: %q", key, got)
			}
		}
	}
}
