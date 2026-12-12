package postgresql

import (
	"context"
	"os"
	"sync"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
)

func TestPostgresSequenceReadsCurrentRowAndCycles(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // Temporary table belongs to this connection.
	_, err = db.Exec(`CREATE TEMP TABLE reststubs(id integer,project_id integer,type text,response_body text,response_delay_ms integer,response_sequence text,response_sequence_index bigint);
 INSERT INTO reststubs VALUES(1,2,'text','current',25,'[{},{"response_body":"","response_delay_ms":0}]',0)`)
	if err != nil {
		t.Fatal(err)
	}
	store := &Storage{db: db}
	stale := models.RestStub{ID: 1, ProjectId: 2, ResponseBody: "old", ResponseSequence: "[]"}
	var wg sync.WaitGroup
	results := make(chan models.RestStub, 6)
	for i := 0; i < cap(results); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := store.NextRestResponse(context.Background(), stale)
			if err != nil {
				t.Error(err)
				return
			}
			results <- got
		}()
	}
	wg.Wait()
	close(results)
	inherited, empty := 0, 0
	for got := range results {
		switch {
		case got.ResponseBody == "current" && got.ResponseDelayMs == 25:
			inherited++
		case got.ResponseBody == "" && got.ResponseDelayMs == 0:
			empty++
		default:
			t.Fatalf("unexpected step: %+v", got)
		}
	}
	if inherited != 3 || empty != 3 {
		t.Fatalf("inherited=%d empty=%d", inherited, empty)
	}
}
