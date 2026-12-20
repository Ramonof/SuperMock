package rest

import (
	"net/http"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// Mountebank decorates an existing response only for a complete preflight.
// Never echo credentials or replace any header on a partial preflight.
func applyMountebankCORS(dst http.Header, req *http.Request) {
	if req.Method != http.MethodOptions {
		return
	}
	origin := req.Header.Values("Origin")
	method := req.Header.Values("Access-Control-Request-Method")
	names := strings.Join(req.Header.Values("Access-Control-Request-Headers"), ", ")
	if len(origin) != 1 || len(method) != 1 || strings.TrimSpace(origin[0]) == "" ||
		!httpguts.ValidHeaderFieldValue(origin[0]) || !httpguts.ValidHeaderFieldName(method[0]) {
		return
	}
	for field := range strings.SplitSeq(names, ",") {
		if !httpguts.ValidHeaderFieldName(strings.Trim(field, " \t")) {
			return
		}
	}
	dst.Set("Access-Control-Allow-Origin", origin[0])
	dst.Set("Access-Control-Allow-Methods", method[0])
	dst.Set("Access-Control-Allow-Headers", names)
}
