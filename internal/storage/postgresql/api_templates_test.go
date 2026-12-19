package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func TestAPITemplateCatalogue(t *testing.T) {
	s := auditTestStorage(t, 104)
	ctx := audit.WithActor(context.Background(), "catalogue-owner")
	list := func() models.TemplateCatalogue {
		t.Helper()
		got, err := s.ListAPITemplates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	initial := list()
	if initial.Templates == nil || len(initial.Templates) != 0 || len(initial.Revision) != 64 {
		t.Fatal(initial)
	}
	first := models.APITemplate{TemplateMetadata: models.TemplateMetadata{Slug: "z", Name: "Orders", Type: "REST", Tags: []string{"orders", "api"}}, Logo: &models.TemplateLogo{Data: []byte{0, 255}, ContentType: "image/png"}, OpenAPI: "openapi: 3.0.3\n", Mappings: []json.RawMessage{json.RawMessage(`{"request":{"url":"/one"}}`)}}
	other := models.APITemplate{TemplateMetadata: models.TemplateMetadata{Slug: "a", Name: "Demo", Type: "Unstructured"}, Mappings: []json.RawMessage{}}
	if err := s.UpdateAPITemplates(ctx, initial.Revision, []models.APITemplate{first, other}, nil); err != nil {
		t.Fatal(err)
	}
	snapshot := list()
	if snapshot.Revision == initial.Revision || len(snapshot.Templates) != 2 || snapshot.Templates[0].Slug != "a" || !snapshot.Templates[1].HasLogo || snapshot.Templates[1].Count != 1 {
		t.Fatal(snapshot)
	}
	if got, err := s.APITemplate(ctx, "z"); err != nil || !reflect.DeepEqual(first, got) {
		t.Fatal(got, err)
	}
	var actor string
	if err := s.db.Get(&actor, "SELECT updated_by FROM api_templates WHERE slug='z'"); err != nil || actor != "catalogue-owner" {
		t.Fatal(actor, err)
	}
	if err := s.UpdateAPITemplates(ctx, initial.Revision, nil, []string{"a", "z"}); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	first.Description = "updated"
	invalid := other
	invalid.Mappings = []json.RawMessage{json.RawMessage("{")}
	if err := s.UpdateAPITemplates(ctx, snapshot.Revision, []models.APITemplate{first, invalid}, []string{"a"}); err == nil {
		t.Fatal("bad mapping accepted")
	}
	if got := list(); !reflect.DeepEqual(got, snapshot) {
		t.Fatal("partial catalogue", got)
	}
	if err := s.UpdateAPITemplates(ctx, snapshot.Revision, []models.APITemplate{first}, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got.Templates) != 1 || got.Revision == snapshot.Revision || got.Templates[0].Description != "updated" {
		t.Fatal(got)
	}
	if _, err := s.APITemplate(ctx, "a"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestAPITemplateUpgradeExistingPersonalWorkspace(t *testing.T) {
	s := auditTestStorage(t, 103)
	var child string
	if err := s.db.Get(&child, `SELECT 'sm_personal_'||replace(gen_random_uuid()::text,'-','')`); err != nil {
		t.Fatal(err)
	}
	schema := pq.QuoteIdentifier(child)
	if _, err := s.db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer s.db.Exec("DROP SCHEMA " + schema + " CASCADE")
	if _, err := s.db.Exec(`INSERT INTO workspace_accounts(user_id,username,personal_schema) VALUES(42,'isolated',$1)`, child); err != nil {
		t.Fatal(err)
	}
	migrate := func(direction string) {
		t.Helper()
		query, err := os.ReadFile("../../../migrations/104_api_templates." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(query)); err != nil {
			t.Fatal(err)
		}
	}
	migrate("up")
	if _, err := s.db.Exec(`INSERT INTO api_templates(slug,summary,definition,updated_by) VALUES('one','{"slug":"one"}','body','owner')`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.Get(&count, "SELECT count(*) FROM "+schema+".api_templates"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	migrate("down")
	var gone bool
	if err := s.db.Get(&gone, `SELECT to_regclass('api_templates') IS NULL AND to_regclass($1) IS NULL`, child+".api_templates"); err != nil || !gone {
		t.Fatal(gone, err)
	}
}
