package rest

import (
	"SuperStub/internal/domain/models"
	"context"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

type concurrentContractStore struct{ widgetStore }

func (s *concurrentContractStore) OpenAPIContract(ctx context.Context, project int, known int64) (models.OpenAPIContract, error) {
	snapshot, err := s.widgetStore.OpenAPIContract(ctx, project, known)
	s.revision++
	s.doc = "newer document"
	return snapshot, err
}

func TestWireSettingsConcurrentContract(t *testing.T) {
	store := &concurrentContractStore{widgetStore{doc: widgetContract, revision: 3, mode: "hard"}}
	service := New(nil, store, store, store, store)
	r := mux.SetURLVars(httptest.NewRequest("PUT", "/", strings.NewReader(`{"openapi":{"validationMode":"soft"}}`)), map[string]string{"project_id": "1"})
	w := httptest.NewRecorder()
	service.wireOpenAPISettings(w, r)
	if w.Code != 409 || store.doc != "newer document" || store.mode != "hard" {
		t.Fatal(w.Code, store.doc, store.mode)
	}
}

func TestWireContractConcurrentDocument(t *testing.T) {
	store := &concurrentContractStore{widgetStore{doc: widgetContract, revision: 3, mode: "hard"}}
	service := New(nil, store, store, store, store)
	r := mux.SetURLVars(httptest.NewRequest("PUT", "/", strings.NewReader(`{"openApi":{"doc":"openapi: 3.0.3\ninfo: {title: Store, version: '1'}\npaths: {}"}}`)), map[string]string{"project_id": "1"})
	w := httptest.NewRecorder()
	service.wireContractDocument(w, r)
	if w.Code != 409 || store.doc != "newer document" {
		t.Fatal(w.Code, store.doc)
	}
}
