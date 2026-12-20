package wireregex

import (
	"regexp"
	"strings"
)

var removeUnicodeFlags = strings.NewReplacer("U", "", "u", "")
var inlineFlags = regexp.MustCompile(`^\(\?([imsuU]*)(?:-([imsuU]+))?([:)])`)

// Java U selects Unicode character classes. Passing it through to RE2
// would make quantifiers ungreedy instead. Keep its scope independently
// of the ordinary i/m/s flags and leave capture group numbering intact.
type unicodeMode struct {
	enabled         bool
	stack           []bool
	brackets, first int
}

// token sees unescaped characters only. Parentheses inside bracket classes,
// including nested classes, cannot open or close an inline flag scope.
func (m *unicodeMode) token(expr string, i int) (string, int) {
	switch expr[i] {
	case '[':
		if m.brackets > 0 && i == m.first && strings.HasPrefix(expr[i:], "[]") {
			break
		}
		m.brackets++
		m.first = i + 1
		if m.first < len(expr) && expr[m.first] == '^' {
			m.first++
		}
	case ']':
		if m.brackets > 0 && i > m.first {
			m.brackets--
		}
	case ')':
		if n := len(m.stack); m.brackets == 0 && n > 0 {
			m.enabled = m.stack[n-1]
			m.stack = m.stack[:n-1]
		}
	case '(':
		if m.brackets != 0 {
			break
		}
		f := inlineFlags.FindStringSubmatch(expr[i:])
		if f == nil || f[3] == ":" {
			m.stack = append(m.stack, m.enabled)
		}
		if f == nil {
			break
		}
		if strings.Contains(f[1], "U") {
			m.enabled = true
		}
		if strings.Contains(f[2], "U") {
			m.enabled = false
		}
		if !strings.ContainsAny(f[0], "uU") {
			return f[0], len(f[0])
		}
		// RE2 already folds Unicode when i is enabled.
		on := removeUnicodeFlags.Replace(f[1])
		off := removeUnicodeFlags.Replace(f[2])
		if off != "" {
			on += "-" + off
		}
		if on == "" && f[3] == ")" {
			return "", len(f[0])
		}
		return "(?" + on + f[3], len(f[0])
	}
	return "", 0
}

func unicodeClass(code byte) string {
	var name string
	switch code {
	case 's', 'S':
		name = "Space"
	case 'd', 'D':
		name = "Digit"
	case 'w', 'W':
		name = "Word"
	}
	body := properties["U="+name]
	if code >= 'A' && code <= 'Z' {
		return "[^" + body + "]"
	}
	return "[" + body + "]"
}
