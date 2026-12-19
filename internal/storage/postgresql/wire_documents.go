package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
)

// Documents are compiled before entering this transaction. Recheck the
// revisions here so a concurrent settings change cannot invalidate that work.
// Update only document contents, preserving validation, federation and other
// settings owned by the project.
func applyWireDocuments(ctx context.Context, tx *sqlx.Tx, project int, docs models.WireDocuments) error {
	write := func(doc *models.WireDocument, insert, update string) error {
		if doc == nil {
			return nil
		}
		var result sql.Result
		var err error
		if doc.Revision == 0 {
			result, err = tx.ExecContext(ctx, insert, project, string(doc.Data))
		} else {
			result, err = tx.ExecContext(ctx, update, project, string(doc.Data), doc.Revision)
		}
		if err != nil {
			return wireWriteError(err)
		}
		count, err := result.RowsAffected()
		if err == nil && count != 1 {
			return storage.ErrConflict
		}
		return err
	}
	if err := write(docs.OpenAPI,
		`INSERT INTO project_openapi_contracts(project_id,document,mode,validate_responses) VALUES($1,$2,'hard',false) ON CONFLICT(project_id) DO NOTHING`,
		`UPDATE project_openapi_contracts SET document=$2,revision=DEFAULT WHERE project_id=$1 AND revision=$3`); err != nil {
		return err
	}
	return write(docs.GraphQL,
		`INSERT INTO project_graphql_schemas(project_id,document,federated) VALUES($1,$2,false) ON CONFLICT(project_id) DO NOTHING`,
		`UPDATE project_graphql_schemas SET document=$2,revision=DEFAULT WHERE project_id=$1 AND revision=$3`)
}
