package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRestoreContractsWithFreshRuntimeRevision(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := context.Background()
	if _, err := s.db.Exec(`BEGIN;
		INSERT INTO project_graphql_schemas(project_id,document,record_calls,federated,validation_mode,generation)
		VALUES(1,'type Query { name: String }',true,true,'soft','{"string":{"fixed":"Archive"}}');
		INSERT INTO project_openapi_contracts(project_id,document,mode,validate_responses,generate_document,generate_defaults,public_documentation,portal_oidc)
		VALUES(1,'{"openapi":"3.0.3","info":{"title":"Inventory","version":"1"},"paths":{}}','hard-spec',true,true,true,true,true);
		COMMIT`); err != nil {
		t.Fatal(err)
	}
	head := func() int64 {
		t.Helper()
		h, err := s.ProjectVersions(ctx, 1, 0, 1)
		if err != nil || len(h) != 1 {
			t.Fatal(h, err)
		}
		return h[0].ID
	}
	first := head()
	read := func(asset string, known int64) (int64, string, error) {
		if asset == "graphql" {
			g, err := s.GraphQLRuntime(ctx, 1, known)
			if err == nil && g.Document != "" && (!g.Federated || !g.Recording || g.Validation != "soft" || !strings.Contains(g.Generation, "Archive")) {
				t.Fatal(g)
			}
			return g.Revision, g.Document, err
		}
		o, err := s.OpenAPIContract(ctx, 1, known)
		if err == nil && o.Document != "" && (!o.GenerateDefaults || !o.GenerateDocument || !o.ValidateResponses || o.Mode != "hard-spec") {
			t.Fatal(o)
		}
		return o.Revision, o.Document, err
	}
	for _, asset := range []string{"graphql", "openapi"} {
		t.Run(asset, func(t *testing.T) {
			old, document, err := read(asset, 0)
			if err != nil || document == "" {
				t.Fatal(document, err)
			}
			var update string
			if asset == "graphql" {
				update = "UPDATE project_graphql_schemas SET document='type Query { id: ID }', revision=DEFAULT, record_calls=false, federated=false, validation_mode='off', generation='{}'"
			} else {
				update = "UPDATE project_openapi_contracts SET document='{}',revision=DEFAULT, generate_defaults=false,generate_document=false,validate_responses=false, mode='soft'"
			}
			if _, err = s.db.Exec(update); err != nil {
				t.Fatal(err)
			}
			restore := func(side, compare string) int64 {
				t.Helper()
				h, err := s.RestoreVersionAsset(ctx, 1, first, models.VersionRestore{Asset: asset, Key: "project", Head: head(), Side: side, Compare: compare})
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			h := restore("before", "latest")
			if asset == "openapi" {
				restored, err := s.OpenAPIContract(ctx, 1, 0)
				if err != nil || restored.PublicDocumentation || !restored.PortalOIDC {
					t.Fatal("unexpected publication on restore", restored, err)
				}
			}
			revision, actual, err := read(asset, old)
			if err != nil || revision <= old || actual != document {
				t.Fatal(revision, actual, err)
			}
			if next := restore("after", ""); next != h {
				t.Fatal("duplicate history", h, next)
			}
			cached, actual, err := read(asset, revision)
			if err != nil || cached != revision || actual != "" {
				t.Fatal("unchanged contract invalidated cache", cached, actual, err)
			}
			restore("before", "")
			if _, _, err = read(asset, 0); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("contract still exists", err)
			}
			restore("after", "")
			recreated, actual, err := read(asset, revision)
			if err != nil || recreated <= revision || actual != document {
				t.Fatal("recreated", recreated, actual, err)
			}
		})
	}
}
