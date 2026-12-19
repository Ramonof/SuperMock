package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
)

const gitColumns = `repository,branch,file_path,revision::text,public_key,key_envelope,synced_digest`

func readGitSettings(row *sql.Row) (openapigit.Settings, error) {
	var v openapigit.Settings
	err := row.Scan(&v.Repository, &v.Branch, &v.File, &v.Revision, &v.PublicKey, &v.Envelope, &v.SyncedDigest)
	return v, err
}

func (s *Storage) OpenAPIGit(ctx context.Context, project int) (openapigit.Settings, error) {
	return readGitSettings(s.db.QueryRowContext(ctx, "SELECT "+gitColumns+" FROM project_openapi_git WHERE project_id=$1", project))
}

// Rotate the deploy key when changing repositories. A branch or file change
// invalidates the previous synchronization point but retains the deploy key.
func (s *Storage) SaveOpenAPIGit(ctx context.Context, project int, c openapigit.Config, revision string) (openapigit.Settings, error) {
	if err := c.Validate(); err != nil {
		return openapigit.Settings{}, err
	}
	prev, err := s.OpenAPIGit(ctx, project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return openapigit.Settings{}, err
	}
	if revision != prev.Revision {
		return openapigit.Settings{}, storage.ErrConflict
	}
	if prev.Repository != c.Repository {
		prev, err = openapigit.NewSettings(project, c)
		if err != nil {
			return openapigit.Settings{}, err
		}
	}
	query := `INSERT INTO project_openapi_git(project_id,repository,branch,file_path,public_key,key_envelope)
        VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(project_id) DO NOTHING`
	args := []any{project, c.Repository, c.Branch, c.File, prev.PublicKey, prev.Envelope}
	if revision != "" {
		query = `UPDATE project_openapi_git SET repository=$2,branch=$3,file_path=$4,public_key=$5,key_envelope=$6,
            synced_digest=CASE WHEN (repository,branch,file_path)=($2,$3,$4) THEN synced_digest ELSE '' END,
            revision=DEFAULT WHERE project_id=$1 AND revision::text=$7`
		args = append(args, revision)
	}
	v, err := readGitSettings(s.db.QueryRowContext(ctx, query+" RETURNING "+gitColumns, args...))
	if errors.Is(err, sql.ErrNoRows) {
		err = storage.ErrConflict
	}
	return v, err
}

func (s *Storage) DeleteOpenAPIGit(ctx context.Context, project int, revision string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM project_openapi_git WHERE project_id=$1 AND revision::text=$2", project, revision)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return storage.ErrConflict
	}
	return err
}

// The fetch has already completed. Serialize the final write against changes
// to both the repository settings and the saved contract. A successful remote
// push followed by a lost commit response can safely be retried by content.
func (s *Storage) SyncOpenAPIGit(ctx context.Context, project int, revision, digest string, contract models.OpenAPIContract, generation models.OpenAPIStubGeneration, push func(context.Context) error) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE project_openapi_git SET synced_digest=$3,revision=DEFAULT WHERE project_id=$1 AND revision::text=$2`, project, revision, digest)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return storage.ErrConflict
	}
	if push != nil {
		var current int64
		err = tx.GetContext(ctx, &current, "SELECT revision FROM project_openapi_contracts WHERE project_id=$1 FOR UPDATE", project)
		if errors.Is(err, sql.ErrNoRows) || err == nil && current != contract.Revision {
			return storage.ErrConflict
		}
		if err != nil {
			return err
		}
		if err = push(ctx); err != nil {
			return err
		}
	} else if err = putOpenAPIContractTx(ctx, tx, project, contract, &contract.Revision, generation); err != nil {
		return err
	}
	return openAPIStubWriteError(tx.Commit())
}
