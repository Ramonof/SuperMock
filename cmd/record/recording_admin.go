package main

import (
	"net"
	"net/http"
	"strings"
)

// Registration is complete before listeners are started. Each batch uses the
// same lock for automatic, manual and shutdown flushes.
type recordingAdmin struct {
	batches []*recordingBatch
}

func (a *recordingAdmin) register(b *recordingBatch) {
	if a != nil {
		a.batches = append(a.batches, b)
	}
}

func (a *recordingAdmin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path != "/v1/record-many/flush" {
		http.NotFound(w, r)
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, "expected POST", http.StatusMethodNotAllowed)
		return
	}
	if !localAdminRequest(r) {
		http.Error(w, "local requests only", http.StatusForbidden)
		return
	}
	failed := false
	for _, b := range a.batches {
		// A manual retry keeps rejected captures in memory. Only shutdown
		// creates recovery files, and their paths stay out of HTTP responses.
		b.mu.Lock()
		err := b.flushLocked(r.Context())
		b.mu.Unlock()
		if err != nil {
			failed = true
		}
	}
	if failed {
		http.Error(w, "could not flush all recordings", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func localAdminRequest(r *http.Request) bool {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if !strings.EqualFold(host, "localhost") && host != "127.0.0.1" {
		return false
	}
	origin := r.Header.Get("Origin")
	return (origin == "" || origin == "http://"+r.Host) && r.Header.Get("Sec-Fetch-Site") != "cross-site"
}
