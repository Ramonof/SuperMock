package rest

import (
	"net/http"
)

// Capture the final status actually sent by a handler, including errors
// produced while rendering. Informational responses may precede it.
type responseStatusWriter struct {
	http.ResponseWriter
	noResponse bool
	statusCode int
	validation contractCheck
}

func (w *responseStatusWriter) finalStatus() int {
	if w.noResponse {
		return 0
	}
	if w.statusCode == 0 {
		return http.StatusOK
	}
	return w.statusCode
}

func (w *responseStatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *responseStatusWriter) WriteHeader(code int) {
	if w.statusCode != 0 {
		return
	}
	if code >= 200 || code == http.StatusSwitchingProtocols {
		w.statusCode = code
		if c := w.validation.graph.capture; c != nil {
			c.ContentType = w.Header().Get("Content-Type")
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseStatusWriter) Write(body []byte) (int, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(body)
	if c := w.validation.graph.capture; c != nil {
		if err != nil || n != len(body) || n > (1<<20)-len(c.Body) {
			w.validation.graph.capture = nil
		} else {
			c.Body = append(c.Body, body...)
		}
	}
	return n, err
}

func (w *responseStatusWriter) FlushError() error {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
