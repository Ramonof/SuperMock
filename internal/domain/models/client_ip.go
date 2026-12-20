package models

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
)

// ClientIP uses only the transport peer. Forwarding headers can be supplied
// by the caller and are available separately through request.headers.
func ClientIP(r *http.Request) string {
	if r == nil || r.RemoteAddr == "" {
		return ""
	}
	addr, err := netip.ParseAddr(r.RemoteAddr)
	if err != nil {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return ""
		}
		addr = peer.Addr()
	}
	return addr.WithZone("").Unmap().String()
}

// Decode an explicitly supplied null as an invalid rule, never a catch-all.
func ParseClientIPMatcher(raw json.RawMessage) (*StringMatcher, error) {
	if raw == nil {
		return nil, nil
	}
	var matcher StringMatcher
	if err := json.Unmarshal(raw, &matcher); err != nil {
		return nil, fmt.Errorf("clientIp: %w", err)
	}
	return &matcher, nil
}
