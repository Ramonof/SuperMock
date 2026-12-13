package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestSyncOpenAPIStubsAtomically(t *testing.T) {
	s := auditTestStorage(t, 66)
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
			models.OpenAPIStubGeneration{Enabled: on, Build: func() ([]models.RestStub, error) { return stubs, nil }})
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
