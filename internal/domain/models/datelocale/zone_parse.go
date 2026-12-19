package datelocale

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Match the regexp engine's Unicode simple folding, including letters for
// which lowercasing would change the equivalence class (e.g. dotted İ).
func zoneLabelKey(s string) string {
	return strings.Map(func(r rune) rune {
		first := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			first = min(first, other)
		}
		return first
	}, s)
}

type zoneIndex struct {
	pattern string
	offsets map[string][]int
}

// A display name can be shared by many IANA zones, sometimes with different
// offsets. Keep all possibilities until the other fields have been read.
func (p *zoneProfile) indexNames() *zoneIndex {
	index := &zoneIndex{offsets: make(map[string][]int)}
	var labels []string
	for key, names := range p.byZone {
		for _, label := range []string{names.short, names.long} {
			name := zoneLabelKey(label)
			offsets := index.offsets[name]
			if len(offsets) == 0 {
				labels = append(labels, regexp.QuoteMeta(name))
			}
			if !slices.Contains(offsets, key.offset) {
				index.offsets[name] = append(offsets, key.offset)
			}
		}
	}
	// Prefer the full name to a prefix. Use no capturing groups because
	// date patterns map one match group to each date field.
	slices.Sort(labels)
	slices.Reverse(labels)
	index.pattern = "(?i:" + strings.Join(labels, "|") + ")"
	return index
}

func (l *Locale) ZonePattern() string {
	return l.zones().index().pattern
}

func (l *Locale) HasZoneLabel(value string) bool {
	return len(l.zones().index().offsets[zoneLabelKey(value)]) > 0
}

// ResolveZone returns the unique offset in seconds consistent with every
// supplied name and any explicit offset or IANA ID in the same input.
func (l *Locale) ResolveZone(labels []string, id string, explicit *int) (int, error) {
	profile := l.zones()
	offsets := profile.index().offsets
	if len(labels) == 0 {
		return 0, errors.New("missing time zone name")
	}
	var result int
	found := false
candidate:
	for _, offset := range offsets[zoneLabelKey(labels[0])] {
		if explicit != nil && *explicit != offset {
			continue
		}
		for _, label := range labels {
			if id != "" {
				names := profile.byZone[zoneKey{id, offset}]
				if !strings.EqualFold(label, names.short) && !strings.EqualFold(label, names.long) {
					continue candidate
				}
			} else if !slices.Contains(offsets[zoneLabelKey(label)], offset) {
				continue candidate
			}
		}
		if found {
			return 0, errors.New("ambiguous time zone name: include an offset or zone ID")
		}
		result, found = offset, true
	}
	if !found {
		return 0, errors.New("conflicting time zone fields")
	}
	return result, nil
}
