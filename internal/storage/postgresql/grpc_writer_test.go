package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func TestProjectGrpcWriterSerializesDuplicateMethods(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	admin, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("grpc_writer_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	if _, err = admin.Exec("CREATE TABLE " + schema + ".grpc_stubs(id serial primary key,name text,project_id int,created_at timestamptz,path text,response_body text,status_code smallint default 0,status_reason text default '',request_matcher jsonb,response_template boolean not null default false)"); err != nil {
		t.Fatal(err)
	}
	// Give both concurrent transactions independent connections to this test schema.
	connector, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}
	db := sqlx.NewDb(sql.OpenDB(connector), "postgres")
	defer db.Close()
	db.SetMaxOpenConns(2)
	ctx := context.Background()
	one, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	two, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*sql.Conn{one, two} {
		if _, err := c.ExecContext(ctx, "SET search_path TO "+schema); err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	store := Storage{db: db}
	base := models.GrpcStub{ProjectId: 1, Name: "a", Path: "example.API.Read", ResponseBody: "{}"}
	type result struct {
		saved models.GrpcStub
		err   error
	}
	results := make(chan result, 2)
	for _, name := range []string{"one", "two"} {
		candidate := base
		candidate.Name = name
		go func() { row, err := store.writeGrpcStub(ctx, candidate, false); results <- result{row, err} }()
	}
	var saved models.GrpcStub
	conflicts := 0
	for i := 0; i < 2; i++ {
		r := <-results
		if errors.Is(r.err, storage.ErrConflict) {
			conflicts++
		} else if r.err != nil {
			t.Fatal(r.err)
		} else {
			saved = r.saved
		}
	}
	if conflicts != 1 || saved.ID == 0 {
		t.Fatalf("conflicts=%d id=%d", conflicts, saved.ID)
	}
	if _, err := store.writeGrpcStub(ctx, saved, true); err != nil {
		t.Fatal(err)
	}
	other := base
	other.Path = "example.API.Other"
	other, err = store.writeGrpcStub(ctx, other, false)
	if err != nil {
		t.Fatal(err)
	}
	other.Path = base.Path
	if _, err := store.writeGrpcStub(ctx, other, true); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("rename: %v", err)
	}
	base.ProjectId = 2
	if _, err := store.writeGrpcStub(ctx, base, false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		project string
		want    int64
	}{{"2", 0}, {"1", 1}, {"1", 0}} {
		n, err := store.DeleteGrpcStub(ctx, tc.project, fmt.Sprint(saved.ID))
		if err != nil || n != tc.want {
			t.Fatalf("delete in project %s: rows=%d, err=%v", tc.project, n, err)
		}
	}
}
