package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 38_grpc_status.up.sql
var grpcStatusUp string

//go:embed 38_grpc_status.down.sql
var grpcStatusDown string

func TestGrpcStatusUpgradeKeepsExistingStubsOK(t *testing.T) {
	tx := migrationTx(t, "grpc_status_test")
	execSQL(t, tx, "CREATE TABLE grpc_stubs(id int, response_body text); INSERT INTO grpc_stubs VALUES(1,'{}')")
	execSQL(t, tx, grpcStatusUp)
	var ok bool
	if err := tx.QueryRow("SELECT status_code=0 AND status_reason='' AND response_body='{}' FROM grpc_stubs WHERE id=1").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	execSQL(t, tx, "INSERT INTO grpc_stubs(id,status_code,status_reason) VALUES(2,5,'missing')")
	execSQL(t, tx, grpcStatusDown)
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM grpc_stubs").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}
