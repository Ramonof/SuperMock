package postgresql

import (
	"SuperStub/internal/domain/models"
	storageerrors "SuperStub/internal/storage"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

var queryBuilder = squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)

type Storage struct {
	db *sqlx.DB
}

func New(psqlInfo string) (*Storage, error) {
	const op = "storage.postgresql.New"

	db, err := sqlx.Connect("postgres", psqlInfo)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	err = db.Ping()
	if err != nil {
		panic(err)
	}

	fmt.Println("Successfully connected to database!")

	return &Storage{db: db}, nil
}

func (storage *Storage) Close() error {
	err := storage.db.Close()
	if err != nil {
		return err
	}
	return nil
}
func (storage *Storage) SaveStub(ctx context.Context, stub models.RestStub) (int64, error) {
	const op = "storage.postgres.SaveStub"

	rows, err := storage.db.NamedQuery(
		"INSERT INTO reststubs (name, project_id, created_at, path, method, type, response_body, response_status, response_headers, response_sequence, query_params, response_delay_ms) VALUES (:name, :project_id, :created_at, :path, :method, :type, :response_body, :response_status, :response_headers, :response_sequence, :query_params, :response_delay_ms) RETURNING id",
		&stub,
	)
	if err != nil {
		//var sqlErr pq.Error
		//
		//if errors.As(err, &sqlErr) && sqlErr.ExtendedCode == pq.ErrConstraintUnique {
		//	return 0, fmt.Errorf("%s: %w", op, storage.ErrUserExists)
		//}

		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return 0, fmt.Errorf("%w: %s", storageerrors.ErrConflict, pqErr.Constraint)
		}
		return 0, fmt.Errorf("%s: %w", op, err)
	}

	defer rows.Close()
	if !rows.Next() {
		return 0, fmt.Errorf("%s: insert returned no id", op)
	}
	var id int64
	if err := rows.Scan(&id); err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return id, nil
}

func (storage *Storage) Stub(ctx context.Context, projectId string, stubId string) (models.RestStub, error) {
	const op = "storage.postgres.Stub"

	var newStub models.RestStub
	err := storage.db.Get(
		&newStub,
		"SELECT * FROM reststubs WHERE id = $1 AND project_id = $2",
		stubId, projectId)
	if err != nil {
		return models.RestStub{}, err
	}
	return newStub, nil
}

func (storage *Storage) Stubs(ctx context.Context, projectId string) ([]models.RestStub, error) {
	const op = "storage.postgres.Stubs"
	var stubs []models.RestStub

	err := storage.db.Select(&stubs, "SELECT * FROM reststubs WHERE project_id = $1", projectId)

	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return stubs, nil
}

func (storage *Storage) UpdateStub(ctx context.Context, stub models.RestStub) (int64, error) {
	const op = "storage.postgres.SaveStub"

	_, err := storage.db.NamedExec(
		"update reststubs set name=:name, project_id=:project_id, created_at=:created_at, path=:path, method=:method, type=:type, response_body=:response_body, response_status=:response_status, response_headers=:response_headers, response_sequence=:response_sequence, query_params=:query_params, response_delay_ms=:response_delay_ms, response_sequence_index=0 where id=:id",
		&stub,
	)
	if err != nil {
		//var sqlErr pq.Error
		//
		//if errors.As(err, &sqlErr) && sqlErr.ExtendedCode == pq.ErrConstraintUnique {
		//	return 0, fmt.Errorf("%s: %w", op, storage.ErrUserExists)
		//}

		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return 0, fmt.Errorf("%w: %s", storageerrors.ErrConflict, pqErr.Constraint)
		}
		return 0, fmt.Errorf("%s: %w", op, err)
	}

	return 0, nil
}

func (storage *Storage) SaveStubs(ctx context.Context, stubs []models.RestStub) error {
	tx, err := storage.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	query := `INSERT INTO reststubs (name, project_id, created_at, path, method, type, response_body, response_status, response_headers, response_sequence, query_params, response_delay_ms) VALUES (:name, :project_id, :created_at, :path, :method, :type, :response_body, :response_status, :response_headers, :response_sequence, :query_params, :response_delay_ms)`
	for _, stub := range stubs {
		if _, err := tx.NamedExecContext(ctx, query, &stub); err != nil {
			var pqErr *pq.Error
			if errors.As(err, &pqErr) && pqErr.Code == "23505" {
				return fmt.Errorf("%w: %s", storageerrors.ErrConflict, pqErr.Constraint)
			}
			return err
		}
	}
	return tx.Commit()
}

func (storage *Storage) NextRestResponse(ctx context.Context, stub models.RestStub) (models.RestStub, error) {
	var variant models.RestStub
	var index int64
	err := storage.db.QueryRowxContext(ctx, `UPDATE reststubs SET response_sequence_index=response_sequence_index+1 WHERE id=$1 RETURNING response_sequence_index-1`, stub.ID).Scan(&index)
	if err != nil {
		return stub, err
	}
	var variants []models.RestStub
	if err := json.Unmarshal([]byte(stub.ResponseSequence), &variants); err != nil || len(variants) == 0 {
		return stub, nil
	}
	variant = variants[int(index%int64(len(variants)))]
	if variant.ResponseBody == "" {
		variant.ResponseBody = stub.ResponseBody
	}
	if variant.Type == "" {
		variant.Type = stub.Type
	}
	if variant.ResponseStatus == 0 {
		variant.ResponseStatus = stub.ResponseStatus
	}
	if variant.ResponseHeaders == "" {
		variant.ResponseHeaders = stub.ResponseHeaders
	}
	if variant.ResponseDelayMs == 0 {
		variant.ResponseDelayMs = stub.ResponseDelayMs
	}
	variant.ID = stub.ID
	variant.ProjectId = stub.ProjectId
	variant.Path = stub.Path
	variant.Method = stub.Method
	return variant, nil
}

func (storage *Storage) DeleteStub(ctx context.Context, projectId string, stubId string) (int64, error) {
	result, err := storage.db.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id = $1 AND id = $2", projectId, stubId)
	if err != nil {
		return 0, fmt.Errorf("storage.postgres.DeleteStub: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("storage.postgres.DeleteStub: %w", err)
	}
	return deleted, nil
}

func (storage *Storage) RecordRestRequest(ctx context.Context, entry models.RestRequestLog) error {
	_, err := storage.db.ExecContext(ctx, `INSERT INTO rest_request_logs (project_id, stub_id, method, path, status, matched) VALUES ($1,$2,$3,$4,$5,$6)`, entry.ProjectID, entry.StubID, entry.Method, entry.Path, entry.Status, entry.Matched)
	return err
}

func (storage *Storage) RestRequestLogs(ctx context.Context, projectID string, limit int) ([]models.RestRequestLog, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	var logs []models.RestRequestLog
	err := storage.db.SelectContext(ctx, &logs, `SELECT id, project_id, stub_id, method, path, status, matched, created_at::text FROM rest_request_logs WHERE project_id=$1 ORDER BY created_at DESC LIMIT $2`, projectID, limit)
	return logs, err
}
