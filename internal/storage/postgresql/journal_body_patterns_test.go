package postgresql

import (
	"context"
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalBodyPatternsApplyBeforeLimitAndDeleteAtomically(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`INSERT INTO rest_request_logs(project_id, method, path, status, matched, request_body)
		SELECT 1,'POST','/orders',200,true,
			CASE WHEN n IN (130, 259) THEN '{"sku":"tea","qty":1.0}' ELSE '<order><sku>milk</sku></order>' END
		FROM generate_series(1,260) n;
		INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_body) VALUES
			(1,'GET','/orders',200,true,'{"qty":1,"sku":"tea"}'),
			(2,'POST','/orders',200,true,'{"qty":1,"sku":"tea"}'),
			(1,'POST','/orders',200,true,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := Storage{db: db}
	var conditions models.RequestConditions
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"equalToJson":{"qty":1,"sku":"tea"}},{"matchesJsonPath":"$.sku"}]}`), &conditions); err != nil {
		t.Fatal(err)
	}
	f := models.RequestLogFilter{Method: "POST", Path: "/orders", BodyRules: &conditions}
	entries, err := s.FindRestRequests(ctx, "1", f, 1)
	if err != nil || len(entries) != 1 || entries[0].ID != 259 || entries[0].RequestBody != nil {
		t.Fatal(entries, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", f); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	var xml models.RequestConditions
	if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"matchesXPath":"/order/sku[text()='milk']"}]}`), &xml); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{BodyRules: &xml}); err != nil || n != 258 {
		t.Fatal(n, err)
	}
	_, err = db.Exec(`CREATE FUNCTION pg_temp.prevent_removal() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'test rollback'; END $$;
		CREATE TRIGGER prevent_removal BEFORE DELETE ON rest_request_logs FOR EACH ROW WHEN (OLD.id=259)
		EXECUTE FUNCTION pg_temp.prevent_removal()`)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", f); err == nil || n != 0 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", f); err != nil || n != 2 {
		t.Fatal("partial deletion", n, err)
	}
	if _, err := db.Exec("DROP TRIGGER prevent_removal ON rest_request_logs"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{2, 0} {
		if n, err := s.DeleteFilteredRestRequests(ctx, "1", f); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	if n, err := s.CountRestRequests(ctx, "2", f); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{}); err != nil || n != 260 {
		t.Fatal(n, err)
	}
}
