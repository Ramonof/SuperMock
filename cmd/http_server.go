package app

import (
	"net/http"
	"time"
)

func newRESTHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Addr:        "0.0.0.0:8080",
		Handler:     handler,
		ReadTimeout: 15 * time.Second,
		// Chaos, project distribution, fixed stub delay and chunk delivery can each take 60 seconds.
		WriteTimeout: 270 * time.Second,
	}
}
