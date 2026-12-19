package rest

import (
	"fmt"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPlaybackAtomicScenario(t *testing.T) {
	handler, err := NewPlayback([]byte(`{"mappings":[
 {"request":{"method":"GET","urlPath":"/job"},"scenarioName":"Job","requiredScenarioState":"Started","newScenarioState":"Done","response":{"status":202}},
 {"request":{"method":"GET","urlPath":"/job"},"scenarioName":"Job","requiredScenarioState":"Done","response":{"status":200}}
 ]}`))
	if err != nil {
		t.Fatal(err)
	}
	var first atomic.Int32
	var group sync.WaitGroup
	for range 50 {
		group.Add(1)
		go func() {
			defer group.Done()
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "/job", nil))
			switch w.Code {
			case 202:
				first.Add(1)
			case 200:
			default:
				t.Error(w.Code, w.Body.String())
			}
		}()
	}
	group.Wait()
	if first.Load() != 1 {
		t.Fatalf("first response count %d", first.Load())
	}
}

func TestPlaybackRejectsInvalidBundles(t *testing.T) {
	const route = `{"name":"item","request":{"method":"GET","urlPath":"/item"},"response":{"body":"ok"}}`
	for _, data := range []string{`{}`, `{"mappings":null}`, `{"mappings":[]}{}`, `{"mappings":[{"unsupported":true}]}`, fmt.Sprintf(`{"mappings":[%s,%s]}`, route, route), `{"mappings":[{"request":{"urlPath":"/"},"response":{"transformers":["rate-limit"],"transformerParameters":{"rateLimitName":"alpha"}}}]}`} {
		if _, err := NewPlayback([]byte(data)); err == nil {
			t.Fatal("accepted", data)
		}
	}
}
