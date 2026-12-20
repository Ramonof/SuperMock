package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"SuperStub/internal/domain/models"
)

// Force both requests to finish matching before either can write.
type writeBarrier struct {
	*playbackStore
	gate sync.WaitGroup
}

func (s *writeBarrier) WithDynamicState(ctx context.Context, project int, apply func(models.DynamicState) error) error {
	s.gate.Done()
	s.gate.Wait()
	return s.playbackStore.WithDynamicState(ctx, project, apply)
}

func TestConcurrentStatePreconditions(t *testing.T) {
	for _, cond := range []string{
		`"stateMatchers":[{"context":"cart","key":"{{request.path.id}}","matcher":{"absent":true}}]`,
		`"expression":"{{not (state request.path.id context='cart')}}"`,
		`"expression":"{{eq (size (listState 'cart')) 0}}"`,
	} {
		var stub models.RestStub
		raw := `{"id":1,"project_id":1,"name":"reserve","method":"POST","path":"/reserve/{id}","type":"text","response_body":"reserved","request_conditions":{` + cond + `,"stateOperations":[{"operation":"SET","context":"cart","key":"{{request.path.id}}","value":"taken"},{"operation":"SET","context":"audit","key":"log","value":"{{previousValue}}x"}]}}`
		if err := json.Unmarshal([]byte(raw), &stub); err != nil {
			t.Fatal(err)
		}
		store := &writeBarrier{playbackStore: &playbackStore{stubs: []models.RestStub{stub}}}
		store.gate.Add(2)
		service := New(nil, nil, store, nil, nil)
		codes := make(chan int, 2)
		for range 2 {
			go func() {
				w := httptest.NewRecorder()
				service.ServeStub(w, httptest.NewRequest("POST", "/projects/1/reserve/abc", nil))
				codes <- w.Code
			}()
		}
		got := []int{<-codes, <-codes}
		slices.Sort(got)
		if !slices.Equal(got, []int{200, 409}) {
			t.Fatal(cond, got)
		}
		value, err := store.ReadDynamicState(context.Background(), 1, "audit", "log")
		if err != nil || value == nil || *value != "x" {
			t.Fatal("unexpected duplicate effect", value, err)
		}
	}
}
