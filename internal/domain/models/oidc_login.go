package models

import (
	"net/url"
	"strconv"
)

const CLICallbackPath = "/cli/callback"

// CLICallbackAddress returns a canonical IPv4 loopback listener address.
// Both the CLI and the server enforce the same callback constraints.
func CLICallbackAddress(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" {
		return "", false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port < 1024 {
		return "", false
	}
	addr := "127.0.0.1:" + strconv.FormatUint(port, 10)
	if raw != "http://"+addr+CLICallbackPath {
		return "", false
	}
	return addr, true
}

// OIDCLogin is shared by API replicas. Only the initiating client keeps the PKCE verifier.
type OIDCLogin struct {
	Issuer, ClientID, RedirectURI string
	State, Challenge, Nonce       string
}
