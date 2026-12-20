package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestSyncOpenAPIStubsAtomically(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	makeStub := func(name, path, body string) models.RestStub {
		key := name + path
		return models.RestStub{OpenAPISourceKey: &key, ProjectId: 1, Name: name, Path: path, Method: "GET", Type: "text", QueryParams: "{}", ResponseSequence: "[]", ResponseBody: body}
	}
	if _, err := s.db.Exec("INSERT INTO projects(name) VALUES('second')"); err != nil {
		t.Fatal(err)
	}
	manual := makeStub("manual", "/manual", "untouched")
	if _, err := s.SaveStub(ctx, manual); err != nil {
		t.Fatal(err)
	}
	save := func(project int, doc string, on *bool, stubs ...models.RestStub) error {
		return s.PutOpenAPIContract(ctx, project, models.OpenAPIContract{Mode: "soft", Document: doc}, nil,
			models.OpenAPIStubGeneration{Enabled: on, Build: func(bool) ([]models.RestStub, error) { return stubs, nil }})
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	byName := func() map[string]models.RestStub {
		t.Helper()
		rows, err := s.Stubs(ctx, "1")
		check(err)
		res := map[string]models.RestStub{}
		for _, row := range rows {
			res[row.Name] = row
		}
		return res
	}
	on, off := true, false
	a, b := makeStub("A", "/a", "one"), makeStub("B", "/b", "two")
	check(save(1, "first", &on, a, b))
	check(save(2, "other", &on, a))
	first := byName()
	if len(first) != 3 || first["A"].OpenAPISourceKey == nil || first["manual"].OpenAPISourceKey != nil {
		t.Fatal(first)
	}
	a.ResponseBody = "new sample"
	check(save(1, "first", nil, a, b))
	if byName()["A"].ResponseBody != "one" {
		t.Fatal("retry regenerated sample")
	}
	a.Path, b.Path = b.Path, a.Path
	check(save(1, "swapped", nil, a, b))
	rows := byName()
	if rows["A"].ID != first["A"].ID || rows["A"].Path != "/b" || rows["B"].Path != "/a" || rows["A"].ResponseBody != "new sample" {
		t.Fatal(rows)
	}
	before, err := s.OpenAPIContract(ctx, 1, 0)
	check(err)
	if err = save(1, "conflict", nil, makeStub("C", "/manual", "bad")); !errors.Is(err, storage.ErrOpenAPIStubConflict) {
		t.Fatal(err)
	}
	after, err := s.OpenAPIContract(ctx, 1, 0)
	check(err)
	if after != before || len(byName()) != 3 || byName()["manual"].ResponseBody != "untouched" {
		t.Fatal(after, byName())
	}
	check(save(1, "paused", &off))
	if len(byName()) != 3 {
		t.Fatal("pause removed stubs")
	}
	check(save(1, "enabled", &on, a))
	if len(byName()) != 3 || byName()["A"].ID != first["A"].ID {
		t.Fatal(byName())
	}
	check(s.DeleteOpenAPIContract(ctx, 1, nil))
	check(save(1, "recreated", &on, a))
	if byName()["A"].ID != first["A"].ID {
		t.Fatal("lost binding on contract recreation")
	}
	check(save(1, "empty", nil))
	if len(byName()) != 3 || byName()["manual"].ID != first["manual"].ID {
		t.Fatal(byName())
	}
	moved := makeStub("A", "/relocated", "moved")
	check(save(1, "moved", nil, moved))
	rows = byName()
	if len(rows) != 4 || rows["A"].ID != first["A"].ID || rows["A [A/relocated]"].Path != "/relocated" {
		t.Fatal(rows)
	}
	others, err := s.Stubs(ctx, "2")
	check(err)
	if len(others) != 1 || others[0].ResponseBody != "one" {
		t.Fatal(others)
	}
}

func TestResaveUpgradesExistingOpenAPIErrorExamples(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	keyA, keyB, keyCanonical := "previous-a", "previous-b", "canonical"
	first := models.RestStub{OpenAPISourceKey: &keyA, Name: "invalid A", Path: "/orders", Method: "POST", Type: "text", QueryParams: "{}", ResponseStatus: 422, ResponseBody: "a", ResponseSequence: "[]"}
	second := first
	second.OpenAPISourceKey, second.Name, second.ResponseBody = &keyB, "invalid B", "b"
	priority := int32(6)
	second.Priority = &priority
	save := func(rows ...models.RestStub) error {
		on := true
		return s.PutOpenAPIContract(ctx, 1, models.OpenAPIContract{Document: "same specification", Mode: "soft"}, nil,
			models.OpenAPIStubGeneration{Enabled: &on, Build: func(bool) ([]models.RestStub, error) { return rows, nil }})
	}
	if err := save(first, second); err != nil {
		t.Fatal(err)
	}
	before, err := s.Stubs(ctx, "1")
	if err != nil || len(before) != 2 {
		t.Fatal(before, err)
	}
	wantedIDs := map[string]int{}
	for _, row := range before {
		wantedIDs[*row.OpenAPISourceKey] = row.ID
	}
	next := first
	next.OpenAPISourceKey = &keyCanonical
	next.Name, next.ResponseBody = "canonical", "chosen"
	const conditions = `{"openAPIRequestError":{"document":{"openapi":"3.0.3","info":{"title":"x","version":"1"},"paths":{"/orders":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"integer"}}}},"responses":{"422":{"description":"bad"}}}}}}}}`
	if err := json.Unmarshal([]byte(conditions), &next.RequestConditions); err != nil {
		t.Fatal(err)
	}
	next.RequestConditions.OpenAPIRequestError.PreviousExampleKeys = []string{keyA, keyB}
	if err := save(next); err != nil {
		t.Fatal(err)
	}
	next.ResponseBody = "random on retry"
	if err := save(next); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Stubs(ctx, "1")
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		key := *row.OpenAPISourceKey
		switch key {
		case keyCanonical:
			if row.ID != wantedIDs[keyA] || row.ResponseBody != "chosen" {
				t.Fatal(row)
			}
		case keyB:
			if row.ID != wantedIDs[keyB] || row.ResponseBody != "b" || row.Name != "invalid B" {
				t.Fatal(row)
			}
		default:
			t.Fatal(key)
		}
		if row.RequestConditions == nil || row.RequestConditions.OpenAPIRequestError == nil {
			t.Fatal("missing upgraded rule", key)
		}
		rule := row.RequestConditions.OpenAPIRequestError
		r := httptest.NewRequest("POST", "/projects/1/orders", nil)
		r.Header.Set("Content-Type", "application/json")
		if rule.Matches(r, "/orders", "/orders", []byte("3")) || !rule.Matches(r, "/orders", "/orders", []byte("{}")) {
			t.Fatal("wrong upgraded rule", key)
		}
	}
}
