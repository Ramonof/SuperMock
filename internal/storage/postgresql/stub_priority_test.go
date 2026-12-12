package postgresql

import (
	"context"
	"os"
	"strconv"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
)

func TestPersistPriorityThroughRESTAndImportWriters(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TEMP TABLE reststubs(id serial PRIMARY KEY, name text, project_id int,
		created_at timestamptz DEFAULT now(), path text, method text, type text, response_body text,
		response_status int, response_headers text, response_sequence text, query_params text,
		response_delay_ms int, response_sequence_index int DEFAULT 0, priority int NOT NULL DEFAULT 5,
		UNIQUE(project_id,path,method,query_params,priority))`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := Storage{db: db}
	s := models.RestStub{ProjectId: 1, Name: "original", Path: "/items", Method: "GET", Type: "text", QueryParams: "{}"}
	if _, err := store.SaveStub(ctx, s); err != nil {
		t.Fatal(err)
	}
	s, err = store.Stub(ctx, "1", "1")
	if err != nil || s.Priority == nil || *s.Priority != 5 {
		t.Fatalf("default priority %+v: %v", s, err)
	}
	over := int32(1)
	s.Priority = &over
	if _, err := store.UpdateStub(ctx, s); err != nil {
		t.Fatal(err)
	}
	s.Name, s.Priority = "fallback", nil
	if err := store.SaveStubs(ctx, []models.RestStub{s}); err != nil {
		t.Fatal(err)
	}
	for id, want := range []int32{1, 5} {
		got, err := store.Stub(ctx, "1", strconv.Itoa(id+1))
		if err != nil || got.Priority == nil || *got.Priority != want {
			t.Fatalf("id=%d, got %+v, err=%v", id+1, got, err)
		}
	}
}
