package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/storage"
)

func TestGraphQLSchemaRevisionGuards(t *testing.T) {
	ctx := context.Background()
	s := auditTestStorage(t, 79)
	const first = "type Query { first: String }"
	const second = "type Query { second: Int }"
	create := int64(0)
	if err := s.PutGraphQLSchemaAtRevision(ctx, 1, first, true, &create); err != nil {
		t.Fatal(err)
	}
	state, err := s.GraphQLSchema(ctx, 1)
	if err != nil || state.Revision <= 0 || state.Document != first || !state.Federated {
		t.Fatal(state, err)
	}
	conflict := func(err error) {
		t.Helper()
		if !errors.Is(err, storage.ErrConflict) {
			t.Fatal(err)
		}
	}
	conflict(s.PutGraphQLSchemaAtRevision(ctx, 1, second, false, &create))
	if err := s.PutGraphQLRecording(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	conflict(s.PutGraphQLSchemaAtRevision(ctx, 1, second, false, &state.Revision))
	conflict(s.DeleteGraphQLSchemaAtRevision(ctx, 1, &state.Revision))
	current, err := s.GraphQLRuntime(ctx, 1, 0)
	if err != nil || !current.Recording || !current.Federated || current.Document != first || current.Revision == state.Revision {
		t.Fatal(current, err)
	}
	if err := s.PutGraphQLSchemaAtRevision(ctx, 1, second, false, &current.Revision); err != nil {
		t.Fatal(err)
	}
	saved, err := s.GraphQLRuntime(ctx, 1, 0)
	if err != nil || !saved.Recording || saved.Federated || saved.Document != second || saved.Revision == current.Revision {
		t.Fatal(saved, err)
	}
	if err := s.DeleteGraphQLSchemaAtRevision(ctx, 1, &saved.Revision); err != nil {
		t.Fatal(err)
	}
	conflict(s.PutGraphQLSchemaAtRevision(ctx, 1, first, true, &saved.Revision))
	if err := s.PutGraphQLSchemaAtRevision(ctx, 1, first, true, &create); err != nil {
		t.Fatal(err)
	}
	conflict(s.DeleteGraphQLSchemaAtRevision(ctx, 1, &saved.Revision))
}
