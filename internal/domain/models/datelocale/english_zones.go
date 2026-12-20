package datelocale

import (
	_ "embed"
	"regexp"
	"slices"
	"strings"
)

//go:generate java -Dfile.encoding=UTF-8 GenerateEnglishZones.java
//go:embed english_zones.tsv
var englishZones string

// The default English formatter resolves long names to regions. The
// offset comes from the rules for the parsed date, not from the spelling
// "Standard" or "Daylight" in the display name.
var englishRegions, englishPattern = func() (map[string]string, string) {
	regions := map[string]string{}
	var labels []string
	for row := range strings.Lines(englishZones) {
		label, region, ok := strings.Cut(strings.TrimSpace(row), "\t")
		if !ok || label == "" || region == "" {
			panic("invalid English time zone mapping")
		}
		regions[zoneLabelKey(label)] = region
		labels = append(labels, regexp.QuoteMeta(label))
	}
	// The generator sorts names. Match a full name before its prefix.
	slices.Reverse(labels)
	return regions, "(?i:" + strings.Join(labels, "|") + ")"
}()

func EnglishZonePattern() string            { return englishPattern }
func EnglishZoneRegion(label string) string { return englishRegions[zoneLabelKey(label)] }
