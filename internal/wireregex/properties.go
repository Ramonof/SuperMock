package wireregex

import (
	_ "embed"
	"strings"
)

//go:generate java -Xmx256m -Dfile.encoding=UTF-8 Generate.java
//go:embed properties.tsv
var propertyTable string

var properties = func() map[string]string {
	result := make(map[string]string)
	for line := range strings.Lines(propertyTable) {
		names, ranges, _ := strings.Cut(strings.TrimSpace(line), "\t")
		for name := range strings.FieldsSeq(names) {
			result[name] = ranges
		}
	}
	return result
}()

func normalizeProperty(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, "_", ""), " ", ""))
}

// Use the same Unicode version as the reference JDK, including differences
// between a script and its block, and between ASCII and Unicode properties.
func propertyRanges(name string) string {
	if kind, value, ok := strings.Cut(name, "="); ok {
		switch strings.ToLower(kind) {
		case "script", "sc":
			return properties["sc="+normalizeProperty(value)]
		case "block", "blk":
			return properties["blk="+normalizeProperty(value)]
		case "general_category", "gc":
			return properties[value]
		}
		return ""
	}
	if block, ok := strings.CutPrefix(name, "In"); ok {
		return properties["blk="+normalizeProperty(block)]
	}
	if value, ok := strings.CutPrefix(name, "Is"); ok {
		key := normalizeProperty(value)
		if body := properties["is="+key]; body != "" {
			return body
		}
		if body := properties["sc="+key]; body != "" {
			return body
		}
		return properties[value]
	}
	return properties[name]
}

// Read a braced property or a single-letter category. Unknown spellings
// pass through to RE2 for existing Go aliases and syntax diagnostics.
func readProperty(s string, unicodeMode bool) (string, int) {
	if len(s) < 3 {
		return "", 0
	}
	name, n := s[2:3], 3
	if s[2] == '{' {
		end := strings.IndexByte(s[3:min(len(s), 132)], '}')
		if end < 1 {
			return "", 0
		}
		name, n = s[3:3+end], 4+end
	}
	var body string
	if unicodeMode && name != "Word" {
		body = properties["U="+name]
	}
	if body == "" {
		body = propertyRanges(name)
	}
	if body == "" {
		return "", 0
	}
	if s[1] == 'P' {
		return "[^" + body + "]", n
	}
	return "[" + body + "]", n
}
