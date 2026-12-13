// Package uripath handles percent encoding within URI path segments.
package uripath

import (
	"net/url"
	"strings"
)

const digits = "0123456789ABCDEF"

func unreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0
}

func escape(b *strings.Builder, c byte) {
	b.WriteByte('%')
	b.WriteByte(digits[c>>4])
	b.WriteByte(digits[c&15])
}

// CanonicalSegment preserves literal URI delimiters and normalizes equivalent escapes.
func CanonicalSegment(s string) (string, error) {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' {
			if i+2 >= len(s) {
				return "", url.EscapeError(s[i:])
			}
			decoded, err := url.PathUnescape(s[i : i+3])
			if err != nil {
				return "", err
			}
			c = decoded[0]
			i += 2
		} else if strings.IndexByte("!$&'()*+,;=:@", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		if unreserved(c) {
			b.WriteByte(c)
		} else {
			escape(&b, c)
		}
	}
	return b.String(), nil
}

// EncodeComponent escapes data before URI-template delimiters are inserted.
func EncodeComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if unreserved(s[i]) {
			b.WriteByte(s[i])
		} else {
			escape(&b, s[i])
		}
	}
	return b.String()
}
