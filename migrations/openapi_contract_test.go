package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 17_openapi_contracts.up.sql
var contractUp string

//go:embed 17_openapi_contracts.down.sql
var contractDown string

//go:embed 18_openapi_response_validation.up.sql
var validationUp string

//go:embed 18_openapi_response_validation.down.sql
var validationDown string

//go:embed 20_openapi_validation_mode.up.sql
var modeUp string

//go:embed 20_openapi_validation_mode.down.sql
var modeDown string

//go:embed 21_openapi_spec_errors.up.sql
var specErrorsUp string

//go:embed 21_openapi_spec_errors.down.sql
var specErrorsDown string

func TestResponseValidationUpgradePreservesRequestOnlyContract(t *testing.T) {
	tx := migrationTx(t, "supermock_contract_upgrade")
	execSQL(t, tx, "CREATE TABLE projects (id integer PRIMARY KEY); INSERT INTO projects VALUES (1)")
	execSQL(t, tx, contractUp)
	execSQL(t, tx, "INSERT INTO project_openapi_contracts(project_id,document) VALUES(1,'example')")
	execSQL(t, tx, validationUp)
	var responses bool
	if err := tx.QueryRow("SELECT validate_responses FROM project_openapi_contracts WHERE project_id=1").Scan(&responses); err != nil || responses {
		t.Fatal(responses, err)
	}
	execSQL(t, tx, modeUp)
	var mode string
	if err := tx.QueryRow("SELECT mode FROM project_openapi_contracts WHERE project_id=1").Scan(&mode); err != nil || mode != "hard" {
		t.Fatal(mode, err)
	}
	execSQL(t, tx, "UPDATE project_openapi_contracts SET mode='soft' WHERE project_id=1")
	execSQL(t, tx, specErrorsUp)
	if err := tx.QueryRow("SELECT mode FROM project_openapi_contracts WHERE project_id=1").Scan(&mode); err != nil || mode != "soft" {
		t.Fatal(mode, err)
	}
	execSQL(t, tx, "UPDATE project_openapi_contracts SET mode='hard-spec' WHERE project_id=1")
	execSQL(t, tx, specErrorsDown)
	if err := tx.QueryRow("SELECT mode FROM project_openapi_contracts WHERE project_id=1").Scan(&mode); err != nil || mode != "hard" {
		t.Fatal(mode, err)
	}
	execSQL(t, tx, modeDown)
	execSQL(t, tx, validationDown)
	var document string
	if err := tx.QueryRow("SELECT document FROM project_openapi_contracts WHERE project_id=1").Scan(&document); err != nil || document != "example" {
		t.Fatal(document, err)
	}
	execSQL(t, tx, contractDown)
}
