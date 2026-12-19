package models

import (
	"strings"
	"testing"
)

func TestOIDCIdentityFields(t *testing.T) {
	for _, raw := range []string{"http://example.org", "https://a?b", "https://a#", "https://secret@a", "https://a/a b", "https://:443", "https://a\\"} {
		if ValidIssuer(raw) {
			t.Errorf("invalid issuer accepted %q", raw)
		}
	}
	if !ValidIssuer("https://login.example.org:8443/tenant/") || !ValidSubject("Provider|User-42") {
		t.Fatal("valid identity rejected")
	}
	for _, sub := range []string{"", " ", "abc\n", "non-ascii-ю", strings.Repeat("x", 256)} {
		if ValidSubject(sub) {
			t.Errorf("invalid subject accepted %q", sub)
		}
	}
}
