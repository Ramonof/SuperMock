// Package responsefile matches WireMock body file templates against known
// relative paths. It never opens a filename supplied by a request.
package responsefile

import (
	"errors"
	"io/fs"
	"regexp"
	"strings"
)

// Use a marker that cannot occur in a filename. Each substitution matches
// within a single path component, leaving literal punctuation intact.
var slot = regexp.MustCompile(`\{\{\{?[^{}]+\}\}\}?`)

type Pattern string

func Parse(name string) (Pattern, error) {
	if len(name) > 4096 || strings.ContainsRune(name, 0) {
		return "", errors.New("invalid response file template")
	}
	p := slot.ReplaceAllString(name, "\x00")
	if !fs.ValidPath(p) || p == "." || strings.ContainsAny(p, "\\:") || strings.Contains(p, "{{") || strings.Count(p, "/") >= 32 {
		return "", errors.New("invalid response file template path")
	}
	return Pattern(p), nil
}

type Segment struct {
	literal string
	re      *regexp.Regexp
}

func (s Segment) Literal() (string, bool) { return s.literal, s.re == nil }
func (s Segment) Matches(name string) bool {
	if s.re == nil {
		return name == s.literal
	}
	return (!strings.HasPrefix(name, ".") || strings.HasPrefix(s.literal, ".")) && s.re.MatchString(name)
}

type Matcher []Segment

func (p Pattern) Compile() (Matcher, error) {
	parts := strings.Split(string(p), "/")
	out := make(Matcher, len(parts))
	for i, part := range parts {
		out[i].literal = part
		if !strings.ContainsRune(part, 0) {
			continue
		}
		literals := strings.Split(part, "\x00")
		for j := range literals {
			literals[j] = regexp.QuoteMeta(literals[j])
		}
		re, err := regexp.Compile("(?s)^" + strings.Join(literals, ".*") + "$")
		if err != nil {
			return nil, err
		}
		out[i].re = re
	}
	return out, nil
}

func (m Matcher) Matches(path string) bool {
	if path == "." || !fs.ValidPath(path) || strings.ContainsAny(path, "\\:\x00") || strings.Contains(path, "{{") {
		return false
	}
	parts := strings.SplitN(path, "/", len(m)+1)
	if len(parts) != len(m) {
		return false
	}
	for i, part := range parts {
		if !m[i].Matches(part) {
			return false
		}
	}
	return true
}

// ValidateSelection requires an explicit, finite set when a file template
// leaves a local Runner. Call it before reading any files from disk.
func ValidateSelection(name string, paths []string) error {
	if len(paths) == 0 || len(paths) > 4096 {
		return errors.New("expected 1 to 4096 names in supermockFileNames")
	}
	pattern, err := Parse(name)
	if err != nil {
		return err
	}
	match, err := pattern.Compile()
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if seen[path] || !match.Matches(path) {
			return errors.New("duplicate, unsafe or unrelated response filename")
		}
		seen[path] = true
	}
	return nil
}
