package models

import (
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
