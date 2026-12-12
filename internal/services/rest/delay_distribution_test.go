package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRandomDelayMappingsAndSequences(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"urlPath":"/pause","method":"GET"},"response":{"body":"ok","delayDistribution":{"type":"lognormal","median":75,"sigma":0.4,"maxValue":120}}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(3)
	if err != nil {
		t.Fatal(err)
	}
	var v openAPIVariant
	b, err := json.Marshal(variantFromStub(stub))
	if err != nil || json.Unmarshal(b, &v) != nil {
		t.Fatal(string(b), err)
	}
	mapping, err := mappingFromStub(v.stub(3, "/pause", "GET"))
	if err != nil || !reflect.DeepEqual(mapping.Response.Distribution, m.Response.Distribution) {
		t.Fatal(mapping, err)
	}
	stub.ResponseDelayMs = 20
	if validateRestStub(stub) == nil {
		t.Fatal("accepted two delay modes")
	}
	stub.ResponseDelayMs = 0
	steps, err := models.ParseResponseSteps(`[{},{ "response_delay_ms":0},{"delay_distribution":{"type":"uniform","lower":3,"upper":3}}]`)
	if err != nil {
		t.Fatal(err)
	}
	if steps[0].Apply(stub).DelayDistribution != stub.DelayDistribution || steps[1].Apply(stub).ResponseDelayMilliseconds() != 0 || steps[2].Apply(stub).ResponseDelayMilliseconds() != 3 {
		t.Fatal(steps)
	}
	stub.ResponseSequence = `[{"response_delay_ms":9,"delay_distribution":{"type":"uniform","lower":0,"upper":1}}]`
	if validateRestStub(stub) == nil {
		t.Fatal("accepted conflicting modes in a sequence")
	}
}

func TestRandomDelayStopsOnClientCancellation(t *testing.T) {
	ms := 60000
	store := &testStore{stubs: []models.RestStub{{ID: 1, Name: "pause", Method: "GET", Path: "/pause", Type: "text", ResponseBody: "too late", DelayDistribution: &models.DelayDistribution{Type: "uniform", Lower: &ms, Upper: &ms}}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	newTestService(store).ServeStub(w, httptest.NewRequest("GET", "/projects/1/pause", nil).WithContext(ctx))
	if w.Body.Len() != 0 || len(store.logs) != 0 {
		t.Fatal(w.Body, store.logs)
	}
}
