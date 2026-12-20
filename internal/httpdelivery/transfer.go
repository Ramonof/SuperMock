package httpdelivery

import (
	"bytes"
	"net/http"
	"strconv"
)

// ServeHTTP frames the final wire bytes, including any gzip footer. Only
// HTTP/1.1 has chunked transfer encoding. Never add it to HEAD, HTTP/2 or
// responses whose status disallows a body.
func ServeHTTP(w http.ResponseWriter, r *http.Request, next http.Handler, policy string, disableGzip bool) {
	var frame *transferWriter
	if r.ProtoMajor == 1 && r.ProtoMinor == 1 && r.Method != http.MethodHead {
		frame = &transferWriter{ResponseWriter: w, policy: policy}
		w = frame
	}
	if disableGzip {
		next.ServeHTTP(w, r)
	} else {
		ServeGzip(w, r, next)
	}
	if frame != nil {
		frame.finish()
	}
}

// Finish delivers any remaining encoded bytes before the Java worker
// records its afterComplete event. Ordinary handler returns also finish
// the response, so both operations must be idempotent.
func Finish(w http.ResponseWriter) {
	if z, ok := w.(*gzipResponse); ok {
		z.finish()
		w = z.ResponseWriter
	}
	if frame, ok := w.(*transferWriter); ok {
		frame.finish()
	}
}

type transferWriter struct {
	http.ResponseWriter
	policy            string
	file, committed   bool
	status, scheduled int
	buffer            bytes.Buffer
}

func (w *transferWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func transfer(w http.ResponseWriter) *transferWriter {
	for {
		switch v := w.(type) {
		case *transferWriter:
			return v
		case interface{ Unwrap() http.ResponseWriter }:
			w = v.Unwrap()
		default:
			return nil
		}
	}
}

// MarkBodyFile is called only after final mapping selection. File contents
// can be templated or transformed, so comparing body bytes is insufficient.
func MarkBodyFile(w http.ResponseWriter) {
	if f := transfer(w); f != nil {
		f.file = true
	}
}

func (w *transferWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	if status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.status = status
	switch status {
	case http.StatusNoContent, http.StatusResetContent, http.StatusNotModified:
		w.committed = true
		w.ResponseWriter.WriteHeader(status)
	default:
		if w.policy == "always" || w.policy == "body_file" && w.file {
			w.commit(-1)
		}
	}
}

func (w *transferWriter) commit(size int) {
	if size < 0 {
		w.Header().Del("Content-Length")
		w.Header().Set("Transfer-Encoding", "chunked")
	} else {
		w.Header().Del("Transfer-Encoding")
		w.Header().Set("Content-Length", strconv.Itoa(size))
	}
	w.committed = true
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *transferWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.committed {
		return w.ResponseWriter.Write(p)
	}
	return w.buffer.Write(p)
}

// Paced responses flush headers before the first body byte. Use the known
// size for identity responses. With on-the-fly compression only the encoder
// knows the final length, so a flush must switch to streaming.
func (w *transferWriter) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if !w.committed {
		size := -1
		if w.scheduled > 0 && w.Header().Get("Content-Encoding") == "" {
			size = w.scheduled
		}
		w.commit(size)
		if _, err := w.buffer.WriteTo(w.ResponseWriter); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *transferWriter) finish() {
	if w.status == 0 || w.committed {
		return
	}
	w.commit(w.buffer.Len())
	if _, err := w.buffer.WriteTo(w.ResponseWriter); err != nil {
		panic(http.ErrAbortHandler)
	}
}
