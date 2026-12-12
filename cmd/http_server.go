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
		// Allow the full 60-second mock delay plus time to read, render and write.
		WriteTimeout: 90 * time.Second,
	}
}
