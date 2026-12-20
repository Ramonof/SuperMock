package runnerext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/httpdelivery"
	"SuperStub/internal/runnerproxy"
	"SuperStub/internal/services/rest"
)

const maxBody = 20 << 20

// Check framing and part count without retaining a second copy of the body.
// WireMock parses the original bytes for its Request.Part implementation.
func validMultipart(contentType string, body []byte) bool {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "multipart/") {
		return true
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil || params["boundary"] == "" {
		return false
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for n := 0; ; n++ {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			return true
		}
		if err != nil || n >= 1000 {
			return false
		}
		if _, err = io.Copy(io.Discard, part); err != nil {
			return false
		}
	}
}

func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	op := byte('R')
	if r.URL.Path == "/__admin" || strings.HasPrefix(r.URL.Path, "/__admin/") {
		if !localAdmin(r) {
			http.Error(w, "local requests only", 403)
			return
		}
		op = 'A'
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "cannot read extension request within 20 MiB", 413)
		return
	}
	if !validMultipart(r.Header.Get("Content-Type"), body) {
		http.Error(w, "invalid multipart request or more than 1000 parts", http.StatusBadRequest)
		return
	}
	if body == nil {
		body = []byte{}
	}
	headers := r.Header.Clone()
	headers.Set("Host", r.Host)
	client, _, _ := net.SplitHostPort(r.RemoteAddr)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	cookies := make(map[string][]string)
	for _, cookie := range r.Cookies() {
		cookies[cookie.Name] = append(cookies[cookie.Name], cookie.Value)
	}
	requestURI := r.URL.RequestURI()
	payload, err := json.Marshal(map[string]any{"method": r.Method, "url": requestURI, "absoluteUrl": scheme + "://" + r.Host + requestURI,
		"clientIp": client, "protocol": r.Proto, "headers": headers, "bodyAsBase64": body, "cookies": cookies, "loggedDate": time.Now().UnixMilli()})
	if err != nil {
		http.Error(w, "invalid extension request", 400)
		return
	}
	// Admission and evaluation must observe the same mapping bundle. The
	// validator uses its own body reader so filters still see the original.
	ctx := runnerproxy.ListenerContext(r)
	var validate rest.PlaybackResponseCheck
	accepted := true
	reply, err := e.withWorker(ctx, func() (response, error) {
		if op == 'R' && e.openAPI != nil {
			req := r.Clone(ctx)
			req.Body = io.NopCloser(bytes.NewReader(body))
			validate, accepted = e.openAPI.CheckRequest(w, req)
			if !accepted {
				return response{}, nil
			}
		}
		return e.exchange(ctx, op, payload, nil)
	})
	if !accepted {
		return
	}
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			http.Error(w, "request body exceeds 1 MiB for data-exists", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "WireMock extension processing failed", 502)
		return
	}
	if reply.Delivery != 0 {
		// Always release the event, even on disconnect or ErrAbortHandler.
		// A post-serve failure cannot change the HTTP response already written.
		started := time.Now()
		defer func() {
			elapsed := time.Since(started)
			if reply.Delay > 0 && reply.Delay <= (24*time.Hour).Milliseconds() {
				elapsed = max(0, elapsed-time.Duration(reply.Delay)*time.Millisecond)
			}
			receipt, _ := json.Marshal([2]uint64{reply.Delivery, uint64(elapsed)})
			_, _ = e.send(context.WithoutCancel(r.Context()), 'C', receipt, nil)
		}()
	}
	if validate != nil && reply.Matched && reply.Fault == "" && !validate(reply.Status, reply.Headers, reply.Body) {
		return
	}
	if reply.callbacks != nil {
		defer reply.callbacks()
	}
	if reply.BodyFile {
		httpdelivery.MarkBodyFile(w)
	}
	reply.writeTo(w, r)
	httpdelivery.Finish(w)
}

func (reply response) writeTo(w http.ResponseWriter, r *http.Request) {
	if reply.Delay > 0 {
		if reply.Delay > int64((24*time.Hour)/time.Millisecond) {
			http.Error(w, "invalid extension delay", 502)
			return
		}
		timer := time.NewTimer(time.Duration(reply.Delay) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return
		}
	}
	if reply.Fault != "" {
		if reply.Fault.Validate() != nil {
			http.Error(w, "unknown extension fault", 502)
			return
		}
		if _, abort := httpdelivery.SendFault(w, reply.Fault); abort {
			panic(http.ErrAbortHandler)
		}
		return
	}
	for k, values := range reply.Headers {
		switch http.CanonicalHeaderKey(k) {
		case "Content-Length", "Connection", "Transfer-Encoding", "Upgrade", "Trailer", "Keep-Alive", "Proxy-Connection":
			continue
		}
		for _, v := range values {
			w.Header().Add(k, v)
		}
	}
	hasBody := reply.Status != http.StatusNoContent && reply.Status != http.StatusResetContent && reply.Status != http.StatusNotModified
	if reply.Status == http.StatusResetContent {
		w.Header().Set("Content-Length", "0")
	}
	if r.Method == http.MethodHead && hasBody {
		w.Header().Set("Content-Length", strconv.Itoa(len(reply.Body)))
	}
	w.WriteHeader(reply.Status)
	if !hasBody || r.Method == http.MethodHead {
		return
	}
	if reply.Chunks != nil {
		httpdelivery.WritePacedBody(r.Context(), w, reply.Body, *reply.Chunks)
		return
	}
	_, _ = w.Write(reply.Body)
}

func localAdmin(r *http.Request) bool {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	origin := r.Header.Get("Origin")
	return (origin == "" || origin == scheme+"://"+r.Host) && r.Header.Get("Sec-Fetch-Site") != "cross-site"
}
