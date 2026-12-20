package httpdelivery

import (
	"context"
	"errors"
	"net/http"
	"time"

	"SuperStub/internal/domain/models"
)

// WritePacedBody schedules chunks against one clock so time spent writing earlier chunks does
// not accumulate as extra delay. Flush each section as soon as it is due.
func WritePacedBody(ctx context.Context, w http.ResponseWriter, body []byte, d models.ChunkedDelay) {
	count := min(d.NumberOfChunks, len(body))
	if count == 0 {
		return
	}
	if frame := transfer(w); frame != nil {
		frame.scheduled = len(body)
	}
	ctrl := http.NewResponseController(w)
	if err := ctrl.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return
	}
	start := time.Now()
	total := time.Duration(d.TotalDuration) * time.Millisecond
	timer := time.NewTimer(total / time.Duration(count))
	defer timer.Stop()
	for i := 0; i < count; i++ {
		if i > 0 {
			deadline := start.Add(time.Duration(i+1) * total / time.Duration(count))
			timer.Reset(time.Until(deadline))
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
		size := len(body) / (count - i)
		if _, err := w.Write(body[:size]); err != nil {
			return
		}
		if err := ctrl.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return
		}
		body = body[size:]
	}
}
