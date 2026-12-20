package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"SuperStub/internal/domain/models"
)

type journalMetadataRemover interface {
	RemoveRequestsByMetadata(context.Context, int, models.BodyMatcher, func(models.RestRequestLog, time.Time) error) error
}

func loggedRequest(entry models.RestRequestLog, created time.Time) map[string]any {
	result := map[string]any{
		"id": entry.ID, "method": entry.Method, "url": entry.Path,
		"loggedDate": created.UnixMilli(), "loggedDateString": created.UTC().Format("2006-01-02 15:04:05"),
		"browserProxyRequest": false,
	}
	if entry.RequestBody != nil {
		result["body"] = *entry.RequestBody
	}
	if entry.BinaryBody != nil {
		result["bodyAsBase64"] = *entry.BinaryBody
	}
	if fields := entry.RequestFields; fields != nil {
		if fields.ClientIP != "" {
			result["clientIp"] = fields.ClientIP
		}
		if fields.URL != "" {
			result["url"] = fields.URL
			if origin, ok := recordedOriginOrURL(fields, "baseUrl"); ok {
				result["absoluteUrl"] = origin + fields.URL
			}
		}
		headers := map[string]any{}
		for name, values := range fields.Headers {
			if len(values) == 1 {
				headers[name] = values[0]
			} else if len(values) > 1 {
				headers[name] = values
			}
		}
		if len(headers) > 0 {
			result["headers"] = headers
		}
	}
	return result
}

func (s *Rest) RemoveRequestsByMetadata(w http.ResponseWriter, r *http.Request) {
	project, pattern, ok := readMetadataPattern(w, r)
	if !ok {
		return
	}
	store, ok := s.stubProvider.(journalMetadataRemover)
	if !ok {
		http.Error(w, "journal removal unavailable", 500)
		return
	}
	writeJournalArray(w, nil, func(emit func(any) error) error {
		return store.RemoveRequestsByMetadata(r.Context(), project, pattern, func(entry models.RestRequestLog, created time.Time) error {
			return emit(loggedRequest(entry, created))
		})
	})
}

func writeJournalArray(w http.ResponseWriter, total *int64, collect func(func(any) error) error) {
	// A journal can contain many large bodies. Spool details privately
	// and only send a success response once the transaction has committed.
	file, err := os.CreateTemp("", "supermock-journal-*")
	if err != nil {
		http.Error(w, "cannot prepare journal response", 500)
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	enc := json.NewEncoder(file)
	first := true
	err = collect(func(value any) error {
		if !first {
			if _, err := file.WriteString(","); err != nil {
				return err
			}
		}
		first = false
		return enc.Encode(value)
	})
	if err != nil {
		http.Error(w, "could not process journal requests", 500)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	io.WriteString(w, `{"requests":[`)
	if _, err := io.Copy(w, io.NewSectionReader(file, 0, 1<<63-1)); err != nil {
		return
	}
	if total != nil {
		fmt.Fprintf(w, "],\"meta\":{\"total\":%d},\"requestJournalDisabled\":false}\n", *total)
		return
	}
	io.WriteString(w, "]}\n")
}
