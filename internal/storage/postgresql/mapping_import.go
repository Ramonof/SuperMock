package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

const insertMappingWithUUID = "INSERT INTO reststubs (mapping_uuid,mapping_temporary," + restStubColumns + ") VALUES (:mapping_uuid,:mapping_temporary," + restStubValues + ")"

// ImportMappings matches identities before writing. Route and name constraints
// are deferred by lockWireRows so two mappings can exchange routes.
func (s *Storage) ImportMappings(ctx context.Context, project int, rows []models.RestStub, ignoreExisting, deleteOthers bool) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := lockWireRows(ctx, tx, project, true)
	if err != nil {
		return err
	}
	byID := make(map[int]string, len(current))
	byUUID := make(map[string]int, len(current))
	for _, row := range current {
		byID[row.ID] = row.MappingUUID
		byUUID[row.MappingUUID] = row.ID
	}
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		row.ProjectId = project
		if row.ID != 0 {
			id, exists := byID[row.ID]
			if !exists || row.MappingUUID != "" && row.MappingUUID != id {
				return storage.ErrConflict
			}
			row.MappingUUID = id
		} else {
			row.ID = byUUID[row.MappingUUID]
		}
		if row.MappingUUID == "" || seen[row.MappingUUID] {
			return storage.ErrConflict
		}
		seen[row.MappingUUID] = true
		query := insertMappingWithUUID
		if row.ID != 0 {
			if ignoreExisting {
				continue
			}
			query = updateRestStub + ",mapping_temporary=:mapping_temporary,response_sequence_index=0 WHERE project_id=:project_id AND id=:id AND mapping_uuid=:mapping_uuid"
		}
		result, err := tx.NamedExecContext(ctx, query, &row)
		if err != nil {
			return wireWriteError(err)
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return storage.ErrConflict
		}
	}
	if deleteOthers {
		var remove []int
		for id, key := range byID {
			if !seen[key] {
				remove = append(remove, id)
			}
		}
		if len(remove) > 0 {
			result, err := tx.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id=$1 AND id=ANY($2)", project, pq.Array(remove))
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != int64(len(remove)) {
				return storage.ErrConflict
			}
		}
	}
	return wireWriteError(tx.Commit())
}
