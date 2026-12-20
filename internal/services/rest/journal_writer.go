package rest

import (
	"SuperStub/internal/domain/models"
	"context"
	"net/http"
)

type exchangeLogger interface {
	RecordHTTPExchange(context.Context, models.RestRequestLog, *models.JournalResponse) error
}
type journalWriterKey struct{}

// journalWriter observes writes without delaying delivery. Only projects with
// response recording enabled allocate a copy of the headers and body.
type journalWriter struct {
	http.ResponseWriter
	enabled, proxied, head bool
	status                 int
	headers                http.Header
	body                   []byte
	pending                func() error
}

func (s *Rest) ServeJournaledStub(w http.ResponseWriter, r *http.Request) {
	out := &journalWriter{ResponseWriter: w, head: r.Method == http.MethodHead}
	req := r.WithContext(context.WithValue(r.Context(), journalWriterKey{}, out))
	defer func() { r.Body = req.Body }()
	s.ServeStub(out, req)
	if out.pending != nil {
		_ = out.pending()
	}
}

func journalOutput(r *http.Request) *journalWriter {
	out, _ := r.Context().Value(journalWriterKey{}).(*journalWriter)
	return out
}

func (w *journalWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *journalWriter) observe(code int) {
	if w.enabled && w.status == 0 && (code >= 200 || code == 101) {
		w.status = code
		w.headers = w.Header().Clone()
	}
}
func (w *journalWriter) WriteHeader(code int) {
	w.observe(code)
	w.ResponseWriter.WriteHeader(code)
}
func (w *journalWriter) FlushError() error {
	w.observe(200)
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err != nil {
		w.enabled = false
	}
	return err
}
func (w *journalWriter) Write(p []byte) (int, error) {
	w.observe(200)
	n, err := w.ResponseWriter.Write(p)
	if w.enabled && !w.head && w.status != 204 && w.status != 205 && w.status != 304 {
		if err != nil || n != len(p) || n > maxJournalBody-len(w.body) {
			w.enabled = false
			w.body = nil
		} else {
			w.body = append(w.body, p...)
		}
	}
	return n, err
}

func (l capturedJournalLogger) recordExchange(ctx context.Context, entry models.RestRequestLog) error {
	out := l.output
	store, ok := l.requestLogger.(exchangeLogger)
	if !ok || out == nil || !out.enabled || entry.Status < 200 || entry.Status > 599 {
		return l.requestLogger.RecordRestRequest(ctx, entry)
	}
	save := func() error {
		if out.enabled && out.status == entry.Status {
			if reply := l.response(out.headers, out.body, out.proxied); reply != nil {
				return store.RecordHTTPExchange(ctx, entry, reply)
			}
		}
		return l.requestLogger.RecordRestRequest(ctx, entry)
	}
	// Unmatched requests are logged just before the handler writes its 404.
	// Already sent replies must be persisted before webhook dispatch.
	if out.status == 0 && !entry.Matched {
		out.pending = save
		return nil
	}
	return save()
}
