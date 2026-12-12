package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 22_graphql_schemas.up.sql
var graphqlSchemaUp string

//go:embed 22_graphql_schemas.down.sql
var graphqlSchemaDown string

//go:embed 23_graphql_generation.up.sql
var graphGenerationUp string

//go:embed 23_graphql_generation.down.sql
var graphGenerationDown string

//go:embed 24_graphql_validation.up.sql
var graphValidationUp string

//go:embed 24_graphql_validation.down.sql
var graphValidationDown string

//go:embed 25_graphql_journal.up.sql
var graphJournalUp string

//go:embed 25_graphql_journal.down.sql
var graphJournalDown string

//go:embed 26_graphql_federation.up.sql
var graphFederationUp string

//go:embed 26_graphql_federation.down.sql
var graphFederationDown string

func TestGraphQLFederationUpgrade(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_federation_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, "INSERT INTO project_graphql_schemas(project_id,document) VALUES(1,'old schema')")
	execSQL(t, tx, graphFederationUp)
	var enabled bool
	if err := tx.QueryRow("SELECT federated FROM project_graphql_schemas").Scan(&enabled); err != nil || enabled {
		t.Fatal(enabled, err)
	}
	execSQL(t, tx, "UPDATE project_graphql_schemas SET federated=true")
	execSQL(t, tx, graphFederationDown)
	var doc string
	if err := tx.QueryRow("SELECT document FROM project_graphql_schemas").Scan(&doc); err != nil || doc != "old schema" {
		t.Fatal(doc, err)
	}
}

func TestGraphQLRecordingUpgrade(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_recording_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1); CREATE TABLE rest_request_logs(id bigint); INSERT INTO rest_request_logs VALUES(1)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, "INSERT INTO project_graphql_schemas(project_id,document) VALUES(1,'schema')")
	execSQL(t, tx, graphJournalUp)
	var off, empty bool
	if err := tx.QueryRow("SELECT NOT record_calls,graphql_capture IS NULL FROM project_graphql_schemas CROSS JOIN rest_request_logs").Scan(&off, &empty); err != nil || !off || !empty {
		t.Fatal(off, empty, err)
	}
	execSQL(t, tx, graphJournalDown)
	var id int
	if err := tx.QueryRow("SELECT id FROM rest_request_logs").Scan(&id); err != nil || id != 1 {
		t.Fatal(id, err)
	}
}

func TestGraphQLValidationUpgrade(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_validation_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, graphGenerationUp)
	execSQL(t, tx, `INSERT INTO project_graphql_schemas(project_id,document,generation) VALUES(1,'type Query {id:ID}','{"listSize":2}')`)
	execSQL(t, tx, graphValidationUp)
	var mode string
	if err := tx.QueryRow("SELECT validation_mode FROM project_graphql_schemas").Scan(&mode); err != nil || mode != "off" {
		t.Fatal(mode, err)
	}
	execSQL(t, tx, "UPDATE project_graphql_schemas SET validation_mode='hard'")
	execSQL(t, tx, graphValidationDown)
	var n int
	if err := tx.QueryRow("SELECT (generation->>'listSize')::int FROM project_graphql_schemas").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestGraphQLGenerationUpgrade(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_generation_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, "INSERT INTO project_graphql_schemas VALUES(1,'type Query {id:ID}')")
	execSQL(t, tx, graphGenerationUp)
	var settings string
	var old, newRev int64
	if err := tx.QueryRow("SELECT generation::text,revision FROM project_graphql_schemas").Scan(&settings, &old); err != nil || settings != "{}" || old <= 0 {
		t.Fatal(settings, old, err)
	}
	if err := tx.QueryRow(`UPDATE project_graphql_schemas SET generation='{"listSize":0}', revision=DEFAULT RETURNING revision`).Scan(&newRev); err != nil || newRev <= old {
		t.Fatal(newRev, old, err)
	}
	execSQL(t, tx, graphGenerationDown)
	var doc string
	if err := tx.QueryRow("SELECT document FROM project_graphql_schemas").Scan(&doc); err != nil || doc != "type Query {id:ID}" {
		t.Fatal(doc, err)
	}
}

func TestGraphQLSchemaProjectLifecycle(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_schema_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1),(2)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, "INSERT INTO project_graphql_schemas VALUES(1,'first'),(2,'other'); DELETE FROM projects WHERE id=1")
	var remaining int
	if err := tx.QueryRow("SELECT project_id FROM project_graphql_schemas").Scan(&remaining); err != nil || remaining != 2 {
		t.Fatal(remaining, err)
	}
	execSQL(t, tx, graphqlSchemaDown)
	execSQL(t, tx, graphqlSchemaUp)
}
