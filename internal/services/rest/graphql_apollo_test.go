package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

// Exercise the actual HTTP handler, including POST discovery on arbitrary
// paths, without installing Apollo in the application or needing a browser.
func TestApolloSubgraphCompatibility(t *testing.T) {
	if os.Getenv("SUPERMOCK_APOLLO_TEST_DIR") == "" {
		t.Skip("set SUPERMOCK_APOLLO_TEST_DIR to an Apollo Gateway installation")
	}
	endpoint := func(doc, settings string) string {
		t.Helper()
		store := &subgraphStore{current: models.GraphQLRuntime{Revision: 1, Document: doc, Federated: true, Generation: settings, Validation: "hard"}}
		service := New(nil, store, store, store, store)
		var mu sync.Mutex // protect the test store's in-memory journal
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			service.ServeStub(w, r)
		}))
		t.Cleanup(server.Close)
		return server.URL + "/projects/1/v2/graphql"
	}
	const link = `extend schema @link(url:"https://specs.apollo.dev/federation/v2.3",import:["@key"]) `
	catalog := endpoint(link+`type Query{featured: Product!} type Product @key(fields:"sku"){sku:ID! title:String!}`, `{"id":{"fixed":"P42"},"string":{"fixed":"Atlas"}}`)
	reviews := endpoint(link+`type Product @key(fields:"sku"){sku:ID! score:Int!}`, `{"int":{"min":7,"max":7}}`)
	access := endpoint(`extend schema @link(url:"https://specs.apollo.dev/federation/v2.9",import:["@authenticated","@requiresScopes","@policy"])
 type Query @authenticated { product: ID @requiresScopes(scopes:[["list"]]) @policy(policies:[["reader"]]) }`, "{}")
	cart := endpoint(`extend schema @link(url:"https://specs.apollo.dev/federation/v2.8", as:"fed", import:["@key",{name:"@context",as:"@capture"}])
type Query { cart: Cart }
type Cart @capture(name:"shop") @capture(name:"other") { currency:String! total:Price! }
type Price @key(fields:"id") { id:ID! amount(unit:String @fed__fromContext(field:"$shop { currency }")):Int! }`, `{"int":{"min":20,"max":20}}`)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	script := filepath.Join("..", "..", "..", "client2", "my-app", "e2e", "federation_gateway.cjs")
	result, err := exec.CommandContext(ctx, "node", script, catalog, reviews, access, cart).CombinedOutput()
	if err != nil {
		t.Fatalf("Apollo compatibility: %v\n%s", err, result)
	}
	t.Log(string(result))
}
