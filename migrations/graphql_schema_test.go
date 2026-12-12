package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 22_graphql_schemas.up.sql
var graphqlSchemaUp string

//go:embed 22_graphql_schemas.down.sql
var graphqlSchemaDown string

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
