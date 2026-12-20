package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type subgraphStore struct {
	testStore
	graphqlSchemaStore
	current models.GraphQLRuntime
}

func (s *subgraphStore) GraphQLRuntime(context.Context, int, int64) (models.GraphQLRuntime, error) {
	return s.current, nil
}
func (s *subgraphStore) PutGraphQLSchemaAtRevision(_ context.Context, _ int, doc string, federated bool, _ *int64) error {
	s.current = models.GraphQLRuntime{Revision: s.current.Revision + 1, Document: doc, Federated: federated, Generation: `{"string":{"fixed":"total"}}`, Validation: "hard"}
	return nil
}

func TestFederatedSchemaContextRoundTrip(t *testing.T) {
	const source = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.8", import:["@key","@context","@fromContext","@authenticated"])
 type Query { shop:Shop }
 type Shop @context(name:"site"){ locale:String item:Product }
 type Product @key(fields:"id") @authenticated {id:ID! label(lang:String @fromContext(field:"$site { locale }")):String!}`
	store := &subgraphStore{}
	service := New(nil, store, store, store, store)
	save := func(doc string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest("PUT", "/api/v1/projects/1/graphql-schema?federation=true", strings.NewReader(doc)), map[string]string{"project_id": "1"})
		service.ManageGraphQLSchema(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	save(source, 204)
	save(strings.Replace(source, "$site", "$unknown", 1), 400)
	if store.current.Revision != 1 || !store.current.Federated {
		t.Fatal(store.current)
	}
	w := httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("POST", "/projects/1/graphql", strings.NewReader(`{"query":"query Get($key:[_Any!]!,$lang:String){_service{sdl} _entities(representations:$key){...on Product{id label(lang:$lang)}}}","variables":{"key":[{"__typename":"Product","id":"A"}],"lang":"de"}}`)))
	var result struct {
		Data struct {
			Service  struct{ SDL string }         `json:"_service"`
			Entities []struct{ ID, Label string } `json:"_entities"`
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Data.Service.SDL != source || len(result.Data.Entities) != 1 || result.Data.Entities[0].ID != "A" || result.Data.Entities[0].Label != "total" {
		t.Fatal(w.Code, w.Body)
	}
}
