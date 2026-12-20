package postgresql

import (
	"context"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestOpenAPIRenamesReserveExactNamesAndRejectAmbiguity(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	makeStub := func(group, key, body string) models.RestStub {
		return models.RestStub{OpenAPIGroupKey: &group, OpenAPISourceKey: &key, Name: key, Path: "/" + group, Method: "GET", Type: "json", ResponseBody: body, ResponseStatus: 200, QueryParams: "{}", ResponseSequence: "[]"}
	}
	legacy := map[string]string{}
	backfills := 0
	save := func(document string, stubs ...models.RestStub) {
		t.Helper()
		on := true
		err := s.PutOpenAPIContract(ctx, 1, models.OpenAPIContract{Document: document, Mode: "soft"}, nil, models.OpenAPIStubGeneration{
			Enabled: &on, Build: func(bool) ([]models.RestStub, error) { return stubs, nil },
			PreviousGroups: func(previous string) (map[string]string, error) {
				if previous != "old" {
					t.Fatalf("unexpected previous document %q", previous)
				}
				backfills++
				return legacy, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func() map[string]int {
		t.Helper()
		stubs, err := s.Stubs(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, s := range stubs {
			out[*s.OpenAPISourceKey] = s.ID
		}
		return out
	}
	const high = `{"id":9007199254740993,"active":true}`
	first := []models.RestStub{makeStub("many", "old", high), makeStub("many", "exact", "1"), makeStub("single", "before", "2"),
		makeStub("ambiguous", "a", "3"), makeStub("ambiguous", "b", "3"), makeStub("moved", "previous-path", high)}
	for i := range first {
		legacy[*first[i].OpenAPISourceKey] = *first[i].OpenAPIGroupKey
		first[i].OpenAPIGroupKey = nil
	}
	save("old", first...)
	before := read()
	save("new", makeStub("many", "renamed", `{ "active": true, "id": 9007199254740993 }`), makeStub("many", "exact", "5"),
		makeStub("single", "after", "77"), makeStub("ambiguous", "c", "3"), makeStub("new-location", "new-path", high))
	after := read()
	if backfills != 1 || after["renamed"] != before["old"] || after["exact"] != before["exact"] || after["after"] != before["before"] || after["old"] != 0 || after["before"] != 0 {
		t.Fatal(before, after, backfills)
	}
	if after["a"] != before["a"] || after["b"] != before["b"] || after["c"] == 0 || after["c"] == before["a"] || after["c"] == before["b"] || after["previous-path"] != before["previous-path"] || after["new-path"] == before["previous-path"] {
		t.Fatal(before, after)
	}
}
