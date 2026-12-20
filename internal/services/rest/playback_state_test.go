package rest

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestPlaybackStateConcurrentUpdatesAndRollback(t *testing.T) {
	handler, err := NewPlayback([]byte(`{"mappings":[
 {"request":{"method":"POST","urlPath":"/counter"},"response":{"status":200,"headers":{"X-Check":"{{request.body}}"},"body":"{{state 'log'}}","transformers":["response-template"]},"serveEventListeners":[{"name":"change-state","parameters":{"operations":[{"operation":"SET","key":"log","context":"","value":"{{previousValue}}x"}]}}]},
 {"request":{"method":"GET","urlPath":"/counter"},"response":{"body":"{{state 'log'}}","transformers":["response-template"]}}
 ]}`))
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, body string, want int) string {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "/counter", strings.NewReader(body)))
		if w.Code != want {
			t.Error(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	var group sync.WaitGroup
	for range 32 {
		group.Add(1)
		go func() { defer group.Done(); call("POST", "valid", 200) }()
	}
	group.Wait()
	call("POST", "invalid\nheader", 400)
	if got := call("GET", "", 200); got != strings.Repeat("x", 32) {
		t.Fatal(got)
	}
}

func TestPlaybackStateLimitsAndCancellation(t *testing.T) {
	s := new(playbackStore)
	ctx := context.Background()
	if err := s.WithDynamicState(ctx, 1, func(tx models.DynamicState) error {
		for _, key := range []string{"z", "a"} {
			if err := tx.Set("team", key, key); err != nil {
				return err
			}
		}
		return tx.Set("other", "value", "")
	}); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ListDynamicState(ctx, 1, "team", 4); err != nil || strings.Join(list, ",") != "a,z" {
		t.Fatal(list, err)
	}
	if _, err := s.ListDynamicState(ctx, 1, "team", 3); err == nil {
		t.Fatal("ignored list budget")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := s.WithDynamicState(cancelCtx, 1, func(tx models.DynamicState) error {
		cancel()
		return tx.DeleteContext("team")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = s.WithDynamicState(ctx, 1, func(tx models.DynamicState) error {
		if err := tx.Delete("team", "z"); err != nil {
			return err
		}
		return tx.Set("team", "key", strings.Repeat("x", 16<<20))
	}); err == nil {
		t.Fatal("ignored memory limit")
	}
	if value, err := s.ReadDynamicState(ctx, 1, "team", "z"); err != nil || value == nil || *value != "z" {
		t.Fatal(value, err)
	}
	if err = s.WithDynamicState(ctx, 1, func(tx models.DynamicState) error { return tx.DeleteContext("team") }); err != nil {
		t.Fatal(err)
	}
	if v := s.stateSnapshot(); v.size != len("othervalue") || len(v.entries) != 1 {
		t.Fatal(v)
	}
}
