package models

import (
	"net/url"
	"strings"
)

// OIDCLink binds the exact issuer/subject pair. Emails and display names are
// mutable and are never used as account keys.
type OIDCLink struct {
	ID      int64  `db:"id" json:"id,string"`
	Issuer  string `db:"issuer" json:"issuer"`
	Subject string `db:"subject" json:"subject"`
}

func ValidIssuer(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 1024 && u.Scheme == "https" && u.Hostname() != "" &&
		u.User == nil && !strings.ContainsAny(raw, " ?#\\") && strings.HasPrefix(raw, "https://")
}

func ValidSubject(subject string) bool {
	if len(subject) < 1 || len(subject) > 255 || strings.TrimSpace(subject) == "" {
		return false
	}
	for _, r := range subject {
		if r < 32 || r > 126 {
			return false
		}
	}
	return true
}
