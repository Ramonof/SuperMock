package postgresql

import (
	"context"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Serialize changes to the active rows and their displaced defaults. The
// project lock also blocks new mappings via their foreign key.
func lockMappingRows(ctx context.Context, tx *sqlx.Tx, project int) error {
	_, err := tx.ExecContext(ctx, "SELECT id FROM reststubs WHERE project_id=$1 ORDER BY id FOR UPDATE", project)
	return err
}

func mappingSetError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code.Class() == "23" {
		return storage.ErrConflict
	}
	return err
}

// Update in place when possible, retaining journal references. Restoring a
// removed override recreates the original ID. The AFTER trigger retires each
// snapshot only when the corresponding write actually happened.
func (s *Storage) ResetMappings(ctx context.Context, project int) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockProjectForWireChange(ctx, tx, project); err != nil {
		return err
	}
	if err = lockMappingRows(ctx, tx, project); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "SET CONSTRAINTS reststubs_project_name_unique,reststubs_project_route_unique DEFERRED"); err != nil {
		return err
	}
	const fields = "mapping_temporary," + restVersionFields
	for _, query := range []string{
		`DELETE FROM reststubs r WHERE r.project_id=$1 AND r.mapping_temporary
   AND NOT EXISTS (SELECT FROM rest_mapping_defaults d WHERE d.project_id=$1
     AND d.mapping_uuid=r.mapping_uuid AND (d.snapshot->>'id')::integer=r.id)`,
		`UPDATE reststubs r SET (` + fields + `)=(SELECT ` + fields + ` FROM jsonb_populate_record(NULL::reststubs,d.snapshot)),
     response_sequence_index=0
   FROM rest_mapping_defaults d
   WHERE r.project_id=$1 AND r.mapping_temporary AND d.project_id=r.project_id
     AND d.mapping_uuid=r.mapping_uuid AND (d.snapshot->>'id')::integer=r.id`,
		`INSERT INTO reststubs(project_id,id,mapping_uuid,` + fields + `)
    SELECT $1,id,mapping_uuid,` + fields + ` FROM (
      SELECT saved.* FROM rest_mapping_defaults d
      CROSS JOIN LATERAL jsonb_populate_record(NULL::reststubs,d.snapshot) AS saved WHERE d.project_id=$1
    ) AS original`,
	} {
		if _, err = tx.ExecContext(ctx, query, project); err != nil {
			return mappingSetError(err)
		}
	}
	var pending bool
	if err = tx.GetContext(ctx, &pending, `SELECT EXISTS(SELECT FROM reststubs WHERE project_id=$1 AND mapping_temporary)
   OR EXISTS(SELECT FROM rest_mapping_defaults WHERE project_id=$1)`, project); err != nil {
		return err
	}
	if pending {
		return storage.ErrConflict
	}
	return mappingSetError(tx.Commit())
}

func (s *Storage) SaveMappings(ctx context.Context, project int, projectDocument models.OpenAPIProjector) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockProjectForWireChange(ctx, tx, project); err != nil {
		return err
	}
	// Lock the contract before the rows, as in the single-stub write path.
	contract, err := lockPrototypeContract(ctx, tx, project)
	if err != nil {
		return err
	}
	if err = lockMappingRows(ctx, tx, project); err != nil {
		return err
	}
	if contract.GenerateDocument {
		if projectDocument == nil {
			return storage.ErrConflict
		}
		if err = projectTemporaryMappings(ctx, tx, project, contract, projectDocument); err != nil {
			return err
		}
	}
	// Include name in the SET list to fire the existing UPDATE OF triggers
	// for audit and version history. Only the persistence flag changes.
	if _, err = tx.ExecContext(ctx, `UPDATE reststubs SET mapping_temporary=false,name=name
   WHERE project_id=$1 AND mapping_temporary`, project); err != nil {
		return mappingSetError(err)
	}
	var pending bool
	if err = tx.GetContext(ctx, &pending, "SELECT EXISTS(SELECT FROM reststubs WHERE project_id=$1 AND mapping_temporary)", project); err != nil {
		return err
	}
	if pending {
		return storage.ErrConflict
	}
	return mappingSetError(tx.Commit())
}

// Project in local ID order just like individual writes, but publish only
// one revision. Stream the active examples rather than retaining all bodies.
func projectTemporaryMappings(ctx context.Context, tx *sqlx.Tx, project int, contract models.OpenAPIContract, projectDocument models.OpenAPIProjector) error {
	rows, err := tx.QueryxContext(ctx, "SELECT * FROM reststubs WHERE project_id=$1 AND mapping_temporary ORDER BY id", project)
	if err != nil {
		return err
	}
	defer rows.Close()
	original := contract.Document
	for rows.Next() {
		var row models.RestStub
		if err = rows.StructScan(&row); err != nil {
			return err
		}
		row.MappingTemporary = false
		contract.Document, err = projectDocument(contract, row)
		if err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if contract.Document != original {
		_, err = tx.ExecContext(ctx, "UPDATE project_openapi_contracts SET document=$2,revision=DEFAULT WHERE project_id=$1", project, contract.Document)
	}
	return err
}
