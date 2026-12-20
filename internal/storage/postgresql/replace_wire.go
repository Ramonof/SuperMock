package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func wireInsertStatement(stub models.RestStub) string {
	if stub.MappingTemporary {
		return "INSERT INTO reststubs (mapping_temporary," + restStubColumns + ") VALUES (true," + restStubValues + ")"
	}
	return insertRestStub
}

func lockProjectForWireChange(ctx context.Context, tx *sqlx.Tx, project int) error {
	var id int
	err := tx.GetContext(ctx, &id, "SELECT id FROM projects WHERE id=$1 FOR UPDATE", project)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrAppNotFound
	}
	return err
}

func lockWireProject(ctx context.Context, tx *sqlx.Tx, project int) ([]models.RestStub, error) {
	return lockWireRows(ctx, tx, project, false)
}

func lockWireRows(ctx context.Context, tx *sqlx.Tx, project int, identityOnly bool) ([]models.RestStub, error) {
	if err := lockProjectForWireChange(ctx, tx, project); err != nil {
		return nil, err
	}
	var managed bool
	err := tx.GetContext(ctx, &managed, "SELECT generate_stubs OR generate_document FROM project_openapi_contracts WHERE project_id=$1 FOR UPDATE", project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if managed {
		return nil, storage.ErrConflict
	}
	var current []models.RestStub
	columns := "*"
	if identityOnly {
		columns = "id,mapping_uuid,openapi_source_key"
	}
	if err := tx.SelectContext(ctx, &current, "SELECT "+columns+" FROM reststubs WHERE project_id=$1 ORDER BY id FOR UPDATE", project); err != nil {
		return nil, err
	}
	for _, stub := range current {
		if stub.OpenAPISourceKey != nil {
			return nil, storage.ErrConflict
		}
	}
	if _, err := tx.ExecContext(ctx, "SET CONSTRAINTS reststubs_project_name_unique,reststubs_project_route_unique DEFERRED"); err != nil {
		return nil, err
	}
	return current, nil
}

// The project lock blocks new FK references while the current stub rows are
// locked and checked. Keep IDs for matching names, including route swaps.
func (s *Storage) ReplaceWireMappings(ctx context.Context, project int, stubs []models.RestStub, check func([]models.RestStub) error) ([]models.RestStub, error) {
	return s.ReplaceWireMappingsWithDocuments(ctx, project, stubs, check, models.WireDocuments{})
}

func (s *Storage) ReplaceWireMappingsWithDocuments(ctx context.Context, project int, stubs []models.RestStub, check func([]models.RestStub) error, docs models.WireDocuments) ([]models.RestStub, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lockWireMethods(ctx, tx, project, docs.GRPC); err != nil {
		return nil, err
	}
	if docs.GRPCOnly {
		if err = lockProjectForWireChange(ctx, tx, project); err != nil {
			return nil, err
		}
		if err = applyWireGRPC(ctx, tx, project, docs.GRPC, false); err != nil {
			return nil, err
		}
		return nil, wireWriteError(tx.Commit())
	}
	current, err := lockWireProject(ctx, tx, project)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]int, len(current))
	temporary := make(map[int]bool)
	for _, stub := range current {
		existing[stub.Name] = stub.ID
		temporary[stub.ID] = stub.MappingTemporary
	}
	if err := check(current); err != nil {
		return nil, err
	}
	if err = applyWireGRPC(ctx, tx, project, docs.GRPC, false); err != nil {
		return nil, err
	}
	if err = applyWireDocuments(ctx, tx, project, docs); err != nil {
		return nil, err
	}
	for _, stub := range stubs {
		stub.ProjectId = project
		stub.ID = existing[stub.Name]
		query := wireInsertStatement(stub)
		if stub.ID != 0 {
			query = updateRestStub
			if stub.MappingTemporary || temporary[stub.ID] {
				query += ", mapping_temporary=:mapping_temporary"
			}
			query += ", response_sequence_index=0 WHERE project_id=:project_id AND id=:id"
			delete(existing, stub.Name)
		}
		if _, err := tx.NamedExecContext(ctx, query, &stub); err != nil {
			return nil, wireWriteError(err)
		}
	}
	for _, id := range existing {
		if _, err := tx.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id=$1 AND id=$2", project, id); err != nil {
			return nil, err
		}
	}
	// Read the normalized rows before releasing locks. A separate GET after
	// commit could accidentally accept another writer's changes as our own.
	var saved []models.RestStub
	if err := tx.SelectContext(ctx, &saved, "SELECT * FROM reststubs WHERE project_id=$1 ORDER BY id", project); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, wireWriteError(err)
	}
	return saved, nil
}

func wireWriteError(err error) error {
	if rateLimitForeignKeyError(err) {
		return models.ErrUnknownRateLimit
	}
	var pg *pq.Error
	if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23P01") {
		return storage.ErrConflict
	}
	return err
}

// ApplyRecordedMappings plans against locked rows so simultaneous flushes
// cannot lose a priority change or link two steps to the same predecessor.
func (s *Storage) ApplyRecordedMappings(ctx context.Context, project int, plan func([]models.RestStub) ([]models.RestStub, error)) (int, error) {
	return s.applyRecordedMappings(ctx, project, nil, plan)
}

func (s *Storage) ApplyProxyMappings(ctx context.Context, project int, session models.ProxyRecording, plan func([]models.RestStub) ([]models.RestStub, error)) (int, error) {
	return s.applyRecordedMappings(ctx, project, &session, plan)
}

func (s *Storage) applyRecordedMappings(ctx context.Context, project int, session *models.ProxyRecording, plan func([]models.RestStub) ([]models.RestStub, error)) (int, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	current, err := lockWireProject(ctx, tx, project)
	if err != nil {
		return 0, err
	}
	// A late response must not overwrite a stub or extend a scenario after
	// the operator has stopped or replaced the recording session.
	if session != nil {
		var active int64
		err = tx.GetContext(ctx, &active, "SELECT session_id FROM project_proxy_recording WHERE project_id=$1 AND session_id=$2 AND duplicate_policy=$3 FOR SHARE", project, session.ID, session.DuplicatePolicy)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, storage.ErrConflict
		}
		if err != nil {
			return 0, err
		}
	}
	changes, err := plan(current)
	if err != nil {
		return 0, err
	}
	if err = writeRecordedChanges(ctx, tx, project, current, changes); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, wireWriteError(err)
	}
	return len(changes), nil
}

func writeRecordedChanges(ctx context.Context, tx *sqlx.Tx, project int, current, changes []models.RestStub) error {
	ids := make(map[int]string, len(current))
	for _, row := range current {
		ids[row.ID] = row.Name
	}
	for _, row := range changes {
		row.ProjectId = project
		query := wireInsertStatement(row)
		if row.ID == 0 && row.MappingUUID != "" {
			// An import job returns the UUID allocated while planning this transaction.
			query = insertMappingWithUUID
		}
		if row.ID != 0 {
			if name, ok := ids[row.ID]; !ok || name != row.Name {
				return storage.ErrConflict
			}
			delete(ids, row.ID)
			query = updateRestStub + ", response_sequence_index=:response_sequence_index WHERE project_id=:project_id AND id=:id"
		}
		if _, err := tx.NamedExecContext(ctx, query, &row); err != nil {
			return wireWriteError(err)
		}
	}
	return nil
}
