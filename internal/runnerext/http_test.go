package runnerext

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"

	"SuperStub/internal/domain/models"
)

type chunksRecorder struct {
	*httptest.ResponseRecorder
	sizes  []int
	cancel context.CancelFunc
}

func (w *chunksRecorder) Flush() {
	w.sizes = append(w.sizes, w.Body.Len())
	w.ResponseRecorder.Flush()
	if w.cancel != nil && w.Body.Len() > 0 {
		w.cancel()
	}
}

func TestRunnerExtensionsPacing(t *testing.T) {
	reply := response{Status: 200, Body: []byte("abcdefg"), Chunks: &models.ChunkedDelay{NumberOfChunks: 3, TotalDuration: 9}}
	w := &chunksRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest("GET", "/", nil)
	reply.writeTo(w, req)
	if !reflect.DeepEqual(w.sizes, []int{0, 2, 4, 7}) || w.Body.String() != "abcdefg" {
		t.Fatal(w.sizes)
	}
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	w = &chunksRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	reply.writeTo(w, req.WithContext(ctx))
	if !reflect.DeepEqual(w.sizes, []int{0, 2}) {
		t.Fatal(w.sizes)
	}
	for _, status := range []int{204, 304} {
		reply.Status = status
		w = &chunksRecorder{ResponseRecorder: httptest.NewRecorder()}
		reply.writeTo(w, req)
		if w.Body.Len() != 0 || len(w.sizes) != 0 {
			t.Fatal(status)
		}
	}
}
