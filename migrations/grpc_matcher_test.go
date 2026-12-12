package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 39_grpc_request_matcher.up.sql
var grpcMatcherUp string

//go:embed 39_grpc_request_matcher.down.sql
var grpcMatcherDown string

func TestGrpcMatcherMigrationKeepsLegacyFallback(t *testing.T) {
	tx := migrationTx(t, "grpc_matcher_migration")
	execSQL(t, tx, "CREATE TABLE grpc_stubs(id int, project_id int, path text); INSERT INTO grpc_stubs VALUES(1, 4, 'orders.API.Get')")
	execSQL(t, tx, grpcMatcherUp)
	var fallback bool
	if err := tx.QueryRow("SELECT request_matcher IS NULL FROM grpc_stubs WHERE id=1").Scan(&fallback); err != nil || !fallback {
		t.Fatal(fallback, err)
	}
	execSQL(t, tx, grpcMatcherDown)
	var path string
	if err := tx.QueryRow("SELECT path FROM grpc_stubs WHERE id=1").Scan(&path); err != nil || path != "orders.API.Get" {
		t.Fatal(path, err)
	}
}
