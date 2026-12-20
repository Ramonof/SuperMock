package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestSchemaAndContractAudit(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "api designer")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	contract := models.OpenAPIContract{Document: "openapi: 3.0.0", Mode: "hard"}
	check(s.PutOpenAPIContract(ctx, 1, contract, nil, models.OpenAPIStubGeneration{}))
	check(s.PutOpenAPIContract(ctx, 1, contract, nil, models.OpenAPIStubGeneration{}))
	contract.Mode = "soft"
	contract.ValidateResponses = true
	check(s.PutOpenAPIContract(ctx, 1, contract, nil, models.OpenAPIStubGeneration{}))
	check(s.DeleteOpenAPIContract(ctx, 1, nil))
	const doc = "type Query { message: String }"
	check(s.PutGraphQLSchema(ctx, 1, doc, false))
	check(s.PutGraphQLSchema(ctx, 1, doc, false))
	check(s.PutGraphQLSchema(ctx, 1, doc+"\ntype Product { id: ID! }", true))
	check(s.PutGraphQLRecording(ctx, 1, true))
	check(s.PutGraphQLValidation(ctx, 1, "soft"))
	check(s.PutGraphQLGeneration(ctx, 1, `{"listSize":2}`))
	check(s.PutGraphQLGeneration(ctx, 1, `{ "listSize" : 2 }`))
	check(s.DeleteGraphQLSchema(ctx, 1))
	if err := s.PutGraphQLValidation(ctx, 1, "hard"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 100, true)
	check(err)
	slices.Reverse(events)
	var got []string
	for _, e := range events {
		if e.Actor == nil || *e.Actor != "api designer" || e.ResourceType != "contract" {
			t.Fatal(e)
		}
		got = append(got, e.ResourceName+"/"+e.Action+"/"+strings.Join(e.ChangedFields, ","))
	}
	want := []string{
		"OpenAPI/created/", "OpenAPI/updated/mode,validate_responses", "OpenAPI/deleted/",
		"GraphQL/created/", "GraphQL/updated/document,federated", "GraphQL/updated/record_calls", "GraphQL/updated/validation_mode", "GraphQL/updated/generation", "GraphQL/deleted/",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("history = %v", got)
	}
	down, err := os.ReadFile("../../../migrations/46_contract_audit.down.sql")
	check(err)
	_, err = s.db.Exec(string(down))
	check(err)
	check(s.PutOpenAPIContract(ctx, 1, contract, nil, models.OpenAPIStubGeneration{}))
	after, err := s.ProjectAuditEvents(ctx, 1, 0, 100, true)
	if err != nil || len(after) != len(want) {
		t.Fatal(after, err)
	}
}

func TestOpenAPIContractConditionalWrites(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	doc := models.OpenAPIContract{Document: "original", Mode: "hard"}
	var absent int64
	if err := s.PutOpenAPIContract(ctx, 1, doc, &absent, models.OpenAPIStubGeneration{}); err != nil {
		t.Fatal(err)
	}
	saved, err := s.OpenAPIContract(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.PutOpenAPIContract(ctx, 1, doc, &absent, models.OpenAPIStubGeneration{}); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("duplicate create", err)
	}
	// Keep both PostgreSQL connections on the same isolated test schema.
	one, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var schema string
	if err = one.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		one.Close()
		t.Fatal(err)
	}
	s.db.SetMaxOpenConns(2)
	s.db.SetMaxIdleConns(2)
	two, err := s.db.Conn(ctx)
	if err != nil {
		one.Close()
		t.Fatal(err)
	}
	_, err = two.ExecContext(ctx, "SELECT set_config('search_path',$1,false)", schema)
	two.Close()
	one.Close()
	if err != nil {
		t.Fatal(err)
	}
	writes := make(chan error, 2)
	for _, text := range []string{"first edit", "second edit"} {
		edit := doc
		edit.Document = text
		go func() { writes <- s.PutOpenAPIContract(ctx, 1, edit, &saved.Revision, models.OpenAPIStubGeneration{}) }()
	}
	var successes, conflicts int
	for i := 0; i < 2; i++ {
		switch err := <-writes; {
		case err == nil:
			successes++
		case errors.Is(err, storage.ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatal(successes, conflicts)
	}
	if err = s.DeleteOpenAPIContract(ctx, 1, &saved.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("stale deletion", err)
	}
	current, err := s.OpenAPIContract(ctx, 1, 0)
	if err != nil || current.Document == doc.Document || current.Revision == saved.Revision {
		t.Fatal(current, err)
	}
	if err = s.DeleteOpenAPIContract(ctx, 1, &current.Revision); err != nil {
		t.Fatal(err)
	}
	if err = s.PutOpenAPIContract(ctx, 1, doc, &current.Revision, models.OpenAPIStubGeneration{}); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("recreated deleted document", err)
	}
	if err = s.PutOpenAPIContract(ctx, 1, doc, &absent, models.OpenAPIStubGeneration{}); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteOpenAPIContract(ctx, 1, &current.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("deleted new version", err)
	}
}

func TestOpenAPIPortalSecurityAudit(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "portal admin")
	c := models.OpenAPIContract{Document: "openapi: 3.0.3", Mode: "none"}
	on := true
	if err := s.PutOpenAPIContract(ctx, 1, c, nil, models.OpenAPIStubGeneration{PublicDocumentation: &on}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutOpenAPIContract(ctx, 1, c, nil, models.OpenAPIStubGeneration{PortalOIDC: &on}); err != nil {
		t.Fatal(err)
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 20, true)
	if err != nil || len(events) != 2 || strings.Join(events[0].ChangedFields, ",") != "portal_oidc" {
		t.Fatal(events, err)
	}
	saved, err := s.OpenAPIContract(ctx, 1, -1)
	if err != nil || !saved.PortalOIDC || !saved.PublicDocumentation || saved.Document != "" {
		t.Fatal(saved, err)
	}
	if err = s.PutOpenAPIContract(ctx, 1, c, &saved.Revision, models.OpenAPIStubGeneration{}); err != nil {
		t.Fatal(err)
	}
	if after, err := s.OpenAPIContract(ctx, 1, 0); err != nil || !after.PortalOIDC || !after.PublicDocumentation || after.Revision == saved.Revision {
		t.Fatal(after, err)
	}
}
