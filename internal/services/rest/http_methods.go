package rest

import "net/http"

// The requester dispatches directly to ServeStub. Supporting another inbound
// method here must not expand what a webhook or a recording proxy can send.
func mockRequestMethod(method string) bool {
	return method == "QUERY" || method == http.MethodTrace || validHTTPMethod(method)
}
