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
		// Allow 60 seconds of initial latency and 60 seconds of paced delivery, plus request processing.
		WriteTimeout: 150 * time.Second,
	}
}
