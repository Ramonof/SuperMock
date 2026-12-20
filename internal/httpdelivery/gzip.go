package httpdelivery

import (
	"compress/gzip"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/net/http/httpguts"
)

// Like WireMock's HTTP adapter, require an explicit gzip token. Reject
// malformed quality values instead of treating them as implicit consent.
var gzipQuality = regexp.MustCompile(`(?i)^q[ \t]*=[ \t]*(?:1(?:\.0{0,3})?|0\.[0-9]{1,3})$`)

func acceptsGzip(h http.Header) bool {
	for _, line := range h.Values("Accept-Encoding") {
		for entry := range strings.SplitSeq(line, ",") {
			name, params, weighted := strings.Cut(entry, ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			if !weighted {
				return true
			}
			quality := strings.TrimSpace(params)
			if gzipQuality.MatchString(quality) && strings.ContainsAny(quality, "123456789") {
				return true
			}
		}
	}
	return false
}

func compressible(h http.Header, status int) bool {
	if status < 200 || status == 204 || status == 205 || status == 206 || status == 304 ||
		h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" ||
		httpguts.HeaderValuesContainsToken(h.Values("Cache-Control"), "no-transform") {
		return false
	}
	media, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	media = strings.ToLower(strings.TrimSpace(media))
	switch media {
	case "text/event-stream", "application/zip", "application/gzip", "application/x-gzip", "application/x-7z-compressed", "application/x-rar-compressed", "application/zstd", "application/x-bzip2", "application/x-xz", "font/woff", "font/woff2":
		return false
	case "image/svg+xml":
		return true
	}
	return !strings.HasPrefix(media, "image/") && !strings.HasPrefix(media, "video/") && !strings.HasPrefix(media, "audio/")
}

var compressors = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

// ServeGzip wraps only Runner HTTP services. Validation, proxy rewriting,
// response transformers and callbacks continue to use the original body.
func ServeGzip(w http.ResponseWriter, r *http.Request, next http.Handler) {
	switch r.Method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		next.ServeHTTP(w, r)
		return
	}
	out := &gzipResponse{ResponseWriter: w, enabled: acceptsGzip(r.Header) && r.Header.Get("Range") == "" &&
		!httpguts.HeaderValuesContainsToken(r.Header.Values("Cache-Control"), "no-transform")}
	next.ServeHTTP(out, r)
	out.finish()
}

func (out *gzipResponse) finish() {
	if out.status != 0 && !out.started {
		out.start(nil)
	}
	if z := out.writer; z != nil {
		out.writer = nil
		err := z.Close()
		z.Reset(io.Discard)
		compressors.Put(z)
		if err != nil {
			panic(http.ErrAbortHandler)
		}
	}
}

type gzipResponse struct {
	http.ResponseWriter
	status           int
	enabled, started bool
	writer           *gzip.Writer
}

func (w *gzipResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *gzipResponse) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	if code < 200 {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.status = code
}

// Delay the final header until the first write so content sniffing sees
// the original bytes, not the gzip signature. Flush also commits headers.
func (w *gzipResponse) start(first []byte) {
	if w.started {
		return
	}
	w.started = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	h := w.Header()
	if h.Get("Content-Type") == "" && h.Get("Content-Encoding") == "" && len(first) > 0 {
		h.Set("Content-Type", http.DetectContentType(first))
	}
	if compressible(h, w.status) {
		vary := h.Values("Vary")
		if !httpguts.HeaderValuesContainsToken(vary, "Accept-Encoding") && !httpguts.HeaderValuesContainsToken(vary, "*") {
			h.Add("Vary", "Accept-Encoding")
		}
		if w.enabled {
			h.Del("Content-Length")
			h.Set("Content-Encoding", "gzip")
			if tag := h.Get("ETag"); (strings.HasPrefix(tag, `"`) || strings.HasPrefix(tag, `W/"`)) && strings.HasSuffix(tag, `"`) && len(tag) >= 2 {
				h.Set("ETag", tag[:len(tag)-1]+`--gzip"`)
			}
			w.writer = compressors.Get().(*gzip.Writer)
			w.writer.Reset(w.ResponseWriter)
		}
	}
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *gzipResponse) Write(p []byte) (int, error) {
	w.start(p)
	if w.writer != nil {
		return w.writer.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *gzipResponse) FlushError() error {
	w.start(nil)
	if w.writer != nil {
		if err := w.writer.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
