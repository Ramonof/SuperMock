package rest

import (
	"SuperStub/internal/domain/models"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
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
	save := func() error {
		var reply *models.JournalResponse
		if ok && out != nil && out.enabled && out.status == entry.Status && entry.Status >= 200 && entry.Status <= 599 {
			reply = l.response(out.headers, out.body, out.proxied)
		}
		return persistJournal(ctx, entry.ProjectID, func(ctx context.Context) error {
			if reply != nil {
				return store.RecordHTTPExchange(ctx, entry, reply)
			}
			return l.requestLogger.RecordRestRequest(ctx, entry)
		})
	}
	// Unmatched requests are logged just before the handler writes its 404.
	// Already sent replies must be persisted before webhook dispatch.
	if ok && out != nil && out.enabled && out.status == 0 && !entry.Matched {
		out.pending = save
		return nil
	}
	return save()
}

// Start the timeout at the actual write, including deferred 404 responses.
func persistJournal(parent context.Context, project int, write func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
	defer cancel()
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = write(ctx); err == nil {
			return nil
		}
		// Only retry a confirmed rollback. A lost connection can mean the insert committed.
		var dbErr interface{ SQLState() string }
		if attempt == 3 || !errors.As(err, &dbErr) || (dbErr.SQLState() != "40001" && dbErr.SQLState() != "40P01") {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt) * 50 * time.Millisecond):
		}
	}
	slog.Error("failed to persist REST request log", "project_id", project, "error_type", fmt.Sprintf("%T", err))
	return err
}
