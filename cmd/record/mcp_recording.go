package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"SuperStub/internal/services/rest"
	"github.com/google/uuid"
)

type mcpRecorder struct {
	mu     sync.RWMutex
	active *captureSession
	closed bool
}
type captureSession struct {
	base, destination, proxy string
	port                     int
	count, saved             atomic.Int64
	cancel                   context.CancelFunc
	done                     chan error
	save                     func(context.Context, string, []byte) (string, error)
}
type recordStart struct {
	URL         string `json:"baseUrl" jsonschema:"Target service under an explicit --allow-http-origin"`
	Destination string `json:"destination,omitempty" jsonschema:"cloud:PROJECT_ID saves new mappings. Omit for a count-only session."`
}

func (t *mcpTools) recordingTools(origins httpOrigins) {
	r := &t.recording
	registerTool(t, "capture_record_event", "Add an HTTP exchange to the active session without contacting the upstream. Request headers do not become matchers.", changeTool, r.capture)
	registerTool(t, "start_recording", "Start one loopback proxy. Send traffic to the returned proxyUrl including its private path. Existing mappings are preserved.", changeTool, func(ctx context.Context, in recordStart) (any, error) {
		u, err := url.Parse(in.URL)
		if err != nil || !validHTTPURL(u) || !origins[originKey(u)] {
			return nil, errors.New("recording target requires --allow-http-origin")
		}
		var endpoint string
		if in.Destination != "" {
			raw, ok := strings.CutPrefix(in.Destination, "cloud:")
			project, err := (apiTarget{MockAPIID: raw}).path()
			if !ok || err != nil {
				return nil, errors.New("expected cloud:PROJECT_ID")
			}
			if err := t.request(ctx, "GET", project+"/chaos", nil, nil); err != nil {
				return nil, err
			}
			endpoint = project + "/wiremock/recordings?duplicatePolicy=ignore"
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.active != nil || r.closed {
			return nil, errors.New("recording already active or server closing")
		}
		session := &captureSession{base: in.URL, destination: in.Destination, done: make(chan error, 1)}
		session.save = func(ctx context.Context, _ string, data []byte) (string, error) {
			if endpoint != "" {
				var result struct {
					Changed *int `json:"changed"`
				}
				if err := t.request(ctx, "POST", endpoint, data, &result); err != nil {
					return "", err
				}
				if result.Changed == nil || *result.Changed < 0 || *result.Changed > 1 {
					return "", errors.New("invalid recording result")
				}
				session.count.Add(1)
				if *result.Changed == 0 {
					return "ignored", nil
				}
				session.saved.Add(1)
				return "created", nil
			}
			session.count.Add(1)
			return "captured", nil
		}
		handler, err := (rest.LocalRecordingTarget{URL: in.URL, NoRewriteOriginHostname: true}).Handler(session.save)
		if err != nil {
			return nil, err
		}
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, errors.New("could not start recording proxy")
		}
		// Only clients with this per-session path may make the process persist
		// mappings. Strip the path before forwarding to the upstream service.
		prefix := "/" + uuid.NewString()
		session.proxy = "http://" + listener.Addr().String() + prefix
		session.port = listener.Addr().(*net.TCPAddr).Port
		proxy := http.StripPrefix(prefix, handler)
		guarded := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if !strings.HasPrefix(req.URL.EscapedPath(), prefix+"/") || req.Host != listener.Addr().String() {
				http.NotFound(w, req)
				return
			}
			proxy.ServeHTTP(w, req)
		})
		life, cancel := context.WithCancel(context.Background())
		session.cancel = cancel
		r.active = session
		go func() { session.done <- serveRecorder(life, listener, guarded) }()
		return session.status(), nil
	})
	registerTool(t, "get_recording_status", "Get the current recording address and counts.", readTool, func(_ context.Context, _ struct{}) (any, error) {
		r.mu.RLock()
		defer r.mu.RUnlock()
		if r.active == nil {
			return map[string]bool{"active": false}, nil
		}
		return r.active.status(), nil
	})
	registerTool(t, "stop_recording", "Drain and stop the proxy. Returns captured and persisted request counts.", changeTool, func(_ context.Context, _ struct{}) (any, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.stop()
	})
}
func (s *captureSession) status() map[string]any {
	return map[string]any{"active": true, "baseUrl": s.base, "proxyPort": s.port, "proxyUrl": s.proxy, "destination": s.destination, "recorded": s.count.Load(), "saved": s.saved.Load()}
}
func (r *mcpRecorder) permits(u *url.URL) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active != nil && validHTTPURL(u) && strings.HasPrefix(u.String(), r.active.proxy+"/")
}
func (r *mcpRecorder) stop() (any, error) {
	s := r.active
	if s == nil {
		return nil, errors.New("no active recording")
	}
	r.active = nil
	s.cancel()
	if err := <-s.done; err != nil {
		return nil, errors.New("recording proxy stopped with an error")
	}
	return map[string]int64{"recorded": s.count.Load(), "saved": s.saved.Load()}, nil
}
func (r *mcpRecorder) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	if r.active != nil {
		_, _ = r.stop()
	}
}
