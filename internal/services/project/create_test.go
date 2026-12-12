package project

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type createSaver struct {
	created models.Project
	err     error
}

func (s createSaver) SaveProject(_ context.Context, _ models.Project) (models.Project, error) {
	return s.created, s.err
}

func TestCreateReturnsStoredProject(t *testing.T) {
	var stored models.Project
	if err := json.Unmarshal([]byte(`{"id":73,"name":"test","created_at":"2026-02-03T04:05:06Z"}`), &stored); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		saveErr error
		status  int
	}{
		{"created", nil, 200}, {"write failed", errors.New("write failed"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/projects", strings.NewReader(`{"id":8,"name":"test","created_at":"1999-01-01T00:00:00Z"}`))
			w := httptest.NewRecorder()
			New(nil, createSaver{stored, tc.saveErr}, nil, nil, nil).Create(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if tc.saveErr == nil {
				var got models.Project
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got != stored {
					t.Fatalf("returned %+v, want %+v, err=%v", got, stored, err)
				}
			}
		})
	}
}
