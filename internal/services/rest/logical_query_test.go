package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRepeatedQueryMatchesAcrossMappingRoundTrip(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/items","queryParameters":{"tag":{"equalTo":"green"},"region":{"not":{"equalTo":"east"}}}},"response":{"status":200}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("GET", "/items?tag=blue&tag=green&region=west", nil)
		if !matchesQuery(stub.QueryParams, r.URL.Query()) || !stub.RequestConditions.MatchesRequestFields(r) {
			t.Fatal(stub)
		}
		m, err = mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		stub, err = m.stub(1)
		if err != nil {
			t.Fatal(err)
		}
	}
	stub.RequestConditions.QueryParameters["tag"] = models.StringMatcher{EqualTo: m.Request.Query["tag"].EqualTo}
	if err := validateRestStub(stub); err == nil {
		t.Fatal("accepted two different sources of rules for one query parameter")
	}
}
