package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func requestLogFlags(fs *flag.FlagSet, level *string) {
	set := func(value string) error {
		switch value {
		case "off", "summary", "full":
		default:
			return errors.New("expected off, summary or full")
		}
		if *level != "" && *level != value {
			return errors.New("conflicting request log levels")
		}
		*level = value
		return nil
	}
	fs.Func("request-log-level", "log requests to stderr (off, summary or full)", set)
	alias := func(value string) func(string) error {
		return func(raw string) error {
			enabled, err := strconv.ParseBool(raw)
			if err != nil || !enabled {
				return errors.New("use the flag without a value")
			}
			return set(value)
		}
	}
	fs.BoolFunc("q", "disable request logs", alias("off"))
	fs.BoolFunc("v", "show request and response details", alias("full"))
}

func defaultRequestLog(stderr io.Writer) string {
	if f, ok := stderr.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return "summary"
		}
	}
	return "off"
}

type requestLog struct {
	level  string
	output *log.Logger
}

func (l requestLog) enabled() bool { return l.level == "summary" || l.level == "full" }

func (l requestLog) emit(start time.Time, fields map[string]any) {
	fields["duration_us"] = time.Since(start).Microseconds()
	if line, err := json.Marshal(fields); err == nil {
		l.output.Print(string(line))
	}
}

const logBodyLimit = 16 << 10
const omitted = "[omitted]"
const redacted = "[redacted]"

var logKeyCleaner = strings.NewReplacer("-", "", "_", "", ".", "", " ", "")

func secretField(name string) bool {
	name = logKeyCleaner.Replace(strings.ToLower(name))
	for _, part := range []string{"auth", "cookie", "password", "passwd", "secret", "token", "credential", "session", "signature", "apikey", "privatekey", "accesskey", "passphrase"} {
		if strings.Contains(name, part) {
			return true
		}
	}
	switch name {
	case "key", "code", "pwd", "pin", "sig":
		return true
	}
	return false
}

// Header values may contain arbitrary credentials or URLs with embedded tokens.
// Keep only protocol metadata, even for custom application headers.
func logValues(values map[string][]string, headers bool) map[string]any {
	result := make(map[string]any, len(values))
	for name, vs := range values {
		if headers {
			switch strings.ToLower(name) {
			case "accept", "content-type", "content-length", "content-encoding", "grpc-encoding", "grpc-accept-encoding":
			default:
				result[name] = redacted
				continue
			}
		}
		if secretField(name) {
			result[name] = redacted
		} else {
			result[name] = vs
		}
	}
	return result
}

func redactJSON(v any) {
	switch x := v.(type) {
	case map[string]any:
		for name, value := range x {
			if secretField(name) {
				x[name] = redacted
			} else {
				redactJSON(value)
			}
		}
	case []any:
		for _, item := range x {
			redactJSON(item)
		}
	}
}

func logJSON(data []byte) any {
	if !json.Valid(data) {
		return omitted
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return omitted
	}
	redactJSON(value)
	return value
}

// Observe only bytes already read or written by the handler. Never publish
// a prefix of a truncated document, which could expose a partial credential.
type logBody struct {
	data []byte
	size int64
}

func (b *logBody) Write(p []byte) (int, error) {
	b.size += int64(len(p))
	if b.size <= logBodyLimit {
		b.data = append(b.data, p...)
	} else {
		b.data = nil
	}
	return len(p), nil
}

func (b *logBody) value(h http.Header) any {
	if b.size == 0 {
		return nil
	}
	if b.size > logBodyLimit || h.Get("Content-Encoding") != "" {
		return omitted
	}
	media, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		return omitted
	}
	switch {
	case media == "application/json" || strings.HasSuffix(media, "+json"):
		return logJSON(b.data)
	case media == "application/x-www-form-urlencoded":
		if fields, err := url.ParseQuery(string(b.data)); err == nil {
			return logValues(fields, false)
		}
	}
	return omitted
}

type loggedInput struct {
	io.ReadCloser
	body logBody
	eof  bool
}

func (r *loggedInput) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.body.Write(p[:n])
	if err == io.EOF {
		r.eof = true
	}
	return n, err
}

type loggedResponse struct {
	http.ResponseWriter
	status   int
	hijacked bool
	body     logBody
	full     bool
}

func (w *loggedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *loggedResponse) WriteHeader(code int) {
	if w.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *loggedResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	if w.full {
		w.body.Write(p[:n])
	} else {
		w.body.size += int64(n)
	}
	return n, err
}
func (w *loggedResponse) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if w.status == 0 && err == nil {
		w.status = http.StatusOK
	}
	return err
}
func (w *loggedResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	w.hijacked = err == nil
	return conn, rw, err
}

func (o options) loggedHTTP(next http.Handler) http.Handler {
	l := o.requestLog
	if !l.enabled() && o.telemetry == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		out := &loggedResponse{ResponseWriter: w, full: l.level == "full"}
		if o.telemetry != nil {
			observed, span := o.telemetry.HTTP(r, o.name)
			r = observed
			defer func() { span.EndHTTP(out.status, out.body.size) }()
		}
		var entry map[string]any
		if l.enabled() {
			entry = map[string]any{"service": o.name, "protocol": "http", "method": r.Method, "path": r.URL.EscapedPath()}
		}
		var input loggedInput
		if out.full {
			entry["query"] = logValues(r.URL.Query(), false)
			entry["request_headers"] = logValues(r.Header, true)
			if r.Body != nil && r.Body != http.NoBody {
				r = r.WithContext(r.Context())
				input.ReadCloser = r.Body
				r.Body = &input
			}
		}
		// ErrAbortHandler must reach net/http to reset only this stream.
		// Keep the diagnostic record without logging partial bodies or the panic.
		complete := false
		if l.enabled() {
			defer func() {
				if !complete {
					entry["aborted"] = true
					entry["status"] = out.status
					entry["response_bytes"] = out.body.size
					l.emit(start, entry)
				}
			}()
		}
		next.ServeHTTP(out, r)
		complete = true
		if out.status == 0 && !out.hijacked {
			out.status = http.StatusOK
		}
		if !l.enabled() {
			return
		}
		entry["status"] = out.status
		entry["response_bytes"] = out.body.size
		if out.full {
			if input.body.size > 0 && !input.eof && r.ContentLength != input.body.size {
				entry["request_body"] = omitted
			} else {
				entry["request_body"] = input.body.value(r.Header)
			}
			entry["response_headers"] = logValues(out.Header(), true)
			entry["response_body"] = out.body.value(out.Header())
		}
		l.emit(start, entry)
	})
}
