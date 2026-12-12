package rest

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
)

func TestRecordedOperationAndBinaryResponse(t *testing.T) {
	r := httptest.NewRequest("POST", "/projects/7/", nil)
	body := []byte(`{"query":"query First{one} query Second { ...F } fragment F on Query {two}","operationName":"Second"}`)
	c := captureGraphQLRequest(r, body)
	if c == nil {
		t.Fatal("missing capture")
	}
	w := &responseStatusWriter{ResponseWriter: httptest.NewRecorder(), validation: contractCheck{graph: graphValidation{capture: c}}}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(201)
	w.Write([]byte{0})
	w.Write([]byte{255})
	stub, err := recordedGraphQLStub(models.RestRequestLog{ID: 9, ProjectID: 7, Method: "POST", Path: "/", Status: w.finalStatus()}, c)
	if err != nil || stub.Type != "base64" || stub.ResponseBody != "AP8=" || stub.ResponseStatus != 201 || stub.ResponseHeaders != `{"Content-Type":"application/octet-stream"}` {
		t.Fatal(stub, err)
	}
	if !stub.URLCondition().Accepts("/", "/?query=x") || stub.URLCondition().Accepts("/else", "/else") {
		t.Fatal("root path not isolated")
	}
	matcher := stub.RequestConditions.GraphQLQuery
	if !matcher.Matches(graphql.ReadRequest(r, body)) || matcher.Matches(graphql.ReadRequest(r, bytes.Replace(body, []byte(`"operationName":"Second"`), []byte(`"operationName":"First"`), 1))) {
		t.Fatal("recording selects wrong operation")
	}
	w.Write(bytes.Repeat([]byte("x"), 1<<20))
	if w.validation.graph.capture != nil {
		t.Fatal("truncated response marked convertible")
	}
}
