package postgresql

import (
	"SuperStub/internal/domain/models"
	storageerrors "SuperStub/internal/storage"
	"context"
	"errors"
	"fmt"
	"github.com/Masterminds/squirrel"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

var queryBuilder = squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)

type Storage struct {
	db        *sqlx.DB
	directory *WorkspaceDirectory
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
	if storage.directory != nil {
		storage.directory.close()
	}
	err := storage.db.Close()
	if err != nil {
		return err
	}
	return nil
}

const restStubColumns = `name, project_id, path, method, type, response_body, response_status, response_headers,
     response_sequence, query_params, response_delay_ms, delay_distribution, chunked_delay, fault, rate_limit_name, priority, request_conditions`
const restStubValues = `:name, :project_id, :path, :method, :type, :response_body, :response_status,
     :response_headers, :response_sequence, :query_params, :response_delay_ms, :delay_distribution, :chunked_delay, :fault, :rate_limit_name, COALESCE(:priority, 5),
     COALESCE(:request_conditions, CAST('{}' AS jsonb))`
const insertRestStub = "INSERT INTO reststubs (" + restStubColumns + ") VALUES (" + restStubValues + ")"

func (storage *Storage) SaveStub(ctx context.Context, stub models.RestStub) (models.RestStub, error) {
	return storage.WriteRestStubWithContract(ctx, stub, false, nil)
}

func (storage *Storage) WriteRestStubWithContract(ctx context.Context, stub models.RestStub, update bool, projectDocument models.OpenAPIProjector) (models.RestStub, error) {
	statement := insertRestStub + " RETURNING *"
	if !update && stub.MappingUUID != "" {
		// A mapping may supply its own UUID. Return sql.ErrNoRows for a
		// missing project, including requests made by workspace admins.
		statement = "INSERT INTO reststubs (mapping_uuid,mapping_temporary," + restStubColumns +
			") SELECT :mapping_uuid,:mapping_temporary," + restStubValues + " FROM projects WHERE id=:project_id RETURNING *"
	}
	if update {
		statement = updateRestStub
		if stub.MappingUUID != "" {
			statement += ", mapping_temporary=:mapping_temporary"
		}
		statement += `, response_sequence_index=0
        WHERE id=:id AND project_id=:project_id`
		if stub.MappingUUID != "" {
			statement += " AND mapping_uuid=:mapping_uuid"
		}
		statement += " RETURNING *"
	}
	query, args, err := storage.db.BindNamed(statement, stub)
	if err != nil {
		return models.RestStub{}, err
	}
	var saved models.RestStub
	tx, err := storage.beginAuditedChange(ctx, nil)
	if err != nil {
		return saved, err
	}
	defer tx.Rollback()
	// Lock in the same order as generation from a saved contract.
	var contract models.OpenAPIContract
	if projectDocument != nil {
		contract, err = lockPrototypeContract(ctx, tx, stub.ProjectId)
		if err != nil {
			return saved, err
		}
	}
	err = tx.GetContext(ctx, &saved, query, args...)
	if rateLimitForeignKeyError(err) {
		return models.RestStub{}, models.ErrUnknownRateLimit
	}
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23P01") {
		return models.RestStub{}, fmt.Errorf("%w: %s", storageerrors.ErrConflict, pgErr.Constraint)
	}
	if err != nil {
		return saved, err
	}
	if contract.GenerateDocument {
		document, err := projectDocument(contract, saved)
		if err != nil {
			return models.RestStub{}, err
		}
		if document != contract.Document {
			if _, err := tx.ExecContext(ctx, `UPDATE project_openapi_contracts SET document=$2, revision=DEFAULT WHERE project_id=$1`, saved.ProjectId, document); err != nil {
				return models.RestStub{}, err
			}
		}
	}
	return saved, tx.Commit()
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

	err := storage.db.Select(&stubs, `SELECT r.*, COALESCE(r.rate_limit_name, d.name, '') AS effective_rate_limit
		FROM reststubs r LEFT JOIN rest_rate_limits d ON d.project_id=r.project_id AND d.is_default WHERE r.project_id=$1`, projectId)

	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return stubs, nil
}

const updateRestStub = `UPDATE reststubs SET name=:name, path=:path, method=:method, type=:type,
        response_body=:response_body, response_status=:response_status, response_headers=:response_headers,
        response_sequence=:response_sequence, query_params=:query_params, response_delay_ms=:response_delay_ms, delay_distribution=:delay_distribution, chunked_delay=:chunked_delay, fault=:fault, rate_limit_name=:rate_limit_name,
        priority=COALESCE(:priority, 5), request_conditions=COALESCE(:request_conditions, CAST('{}' AS jsonb))`

func (storage *Storage) UpdateStub(ctx context.Context, stub models.RestStub) (models.RestStub, error) {
	return storage.WriteRestStubWithContract(ctx, stub, true, nil)
}

func (storage *Storage) SaveStubs(ctx context.Context, stubs []models.RestStub) error {
	tx, err := storage.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stub := range stubs {
		if _, err := tx.NamedExecContext(ctx, wireInsertStatement(stub), &stub); err != nil {
			if rateLimitForeignKeyError(err) {
				return models.ErrUnknownRateLimit
			}
			var pqErr *pq.Error
			if errors.As(err, &pqErr) && (pqErr.Code == "23505" || pqErr.Code == "23P01") {
				return fmt.Errorf("%w: %s", storageerrors.ErrConflict, pqErr.Constraint)
			}
			return err
		}
	}
	return tx.Commit()
}

func (storage *Storage) NextRestResponse(ctx context.Context, stub models.RestStub) (models.RestStub, error) {
	return nextRestResponse(ctx, storage.db, stub)
}

func nextRestResponse(ctx context.Context, db sqlx.QueryerContext, stub models.RestStub) (models.RestStub, error) {
	// Read the sequence and its incremented index from the same row version.
	var current models.RestStub
	err := sqlx.GetContext(ctx, db, &current, "UPDATE reststubs SET response_sequence_index=response_sequence_index+1 WHERE id=$1 AND project_id=$2 RETURNING *", stub.ID, stub.ProjectId)
	if err != nil {
		return stub, err
	}
	steps, err := models.ParseResponseSteps(current.ResponseSequence)
	if err != nil || len(steps) == 0 {
		return current, err
	}
	index := (current.ResponseSequenceIndex - 1) % int64(len(steps))
	return steps[index].Apply(current), nil
}

func (storage *Storage) DeleteStub(ctx context.Context, projectId string, stubId string) (int64, error) {
	result, err := storage.execAuditedChange(ctx, "DELETE FROM reststubs WHERE project_id = $1 AND id = $2", projectId, stubId)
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
	_, err := storage.db.ExecContext(ctx, `INSERT INTO rest_request_logs (project_id, stub_id, method, path, status, matched, near_misses, validation_issues, graphql_capture, request_body, request_fields, binary_body, webhook_trace, webhook_events) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT (webhook_trace) WHERE webhook_trace IS NOT NULL DO NOTHING`, entry.ProjectID, entry.StubID, entry.Method, entry.Path, entry.Status, entry.Matched, entry.NearMisses, entry.ValidationIssues, entry.GraphQLCapture, entry.RequestBody, entry.RequestFields, entry.BinaryBody, entry.WebhookTrace, entry.WebhookEvents)
	return err
}
