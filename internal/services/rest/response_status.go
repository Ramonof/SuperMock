package rest

import (
	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3filter"
	"net/http"
)

// Capture the final status actually sent by a handler, including errors
// produced while rendering. Informational responses may precede it.
type responseStatusWriter struct {
	http.ResponseWriter
	statusCode int
	contract   *openapi3filter.RequestValidationInput
	issues     models.ValidationIssues
}

func (w *responseStatusWriter) finalStatus() int {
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
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseStatusWriter) Write(body []byte) (int, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *responseStatusWriter) FlushError() error {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
