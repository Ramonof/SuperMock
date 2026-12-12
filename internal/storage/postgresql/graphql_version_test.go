package postgresql

import (
	"bytes"
	"context"
	"os"
	"testing"
)

func TestGraphQLVersionIgnoresRuntimeRevisions(t *testing.T) {
	s := auditTestStorage(t, 50)
	ctx := context.Background()
	save := func(document string) {
		t.Helper()
		if err := s.PutGraphQLSchema(ctx, 1, document, false); err != nil {
			t.Fatal(err)
		}
	}
	migrate := func(direction string) {
		t.Helper()
		raw, err := os.ReadFile("../../../migrations/51_graphql_version_fields." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	const original = "type Query { a: Int }"
	save(original)
	save(original)
	history, err := s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(history) != 2 || history[0].Count != 0 || history[1].Count != 1 {
		t.Fatal(history, err)
	}
	migrate("up")
	save(original)
	unchanged, err := s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(unchanged) != 2 || unchanged[0].ID != history[0].ID {
		t.Fatal(unchanged, err)
	}
	for _, latest := range []bool{false, true} {
		d, err := s.ProjectVersionDiff(ctx, 1, history[0].ID, latest, "", "")
		if err != nil || len(d.Changes) != 0 {
			t.Fatal(d, err)
		}
	}
	d, err := s.ProjectVersionDiff(ctx, 1, history[1].ID, false, "graphql", "project")
	if err != nil || len(d.Changes) != 1 || bytes.Contains(d.Changes[0].After, []byte(`"revision"`)) || !bytes.Contains(d.Changes[0].After, []byte(original)) {
		t.Fatal(d, err)
	}
	save("type Query { b: Int }")
	d, err = s.ProjectVersionDiff(ctx, 1, history[1].ID, true, "graphql", "project")
	if err != nil || len(d.Changes) != 1 || !bytes.Contains(d.Changes[0].Before, []byte(original)) || bytes.Contains(d.Changes[0].After, []byte(`"revision"`)) {
		t.Fatal(d, err)
	}
	save(original)
	d, err = s.ProjectVersionDiff(ctx, 1, history[1].ID, true, "", "")
	if err != nil || len(d.Changes) != 0 {
		t.Fatal(d, err)
	}
	migrate("down")
	save(original)
	history, err = s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(history) != 5 || history[0].Count != 0 {
		t.Fatal(history, err)
	}
}
