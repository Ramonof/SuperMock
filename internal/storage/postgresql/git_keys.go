package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func gitKeyError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23503") {
		return storage.ErrConflict
	}
	return err
}

func (s *Storage) CreateGitKey(ctx context.Context, name, repository string) (openapigit.SSHKey, error) {
	key, sealed, err := openapigit.NewSSHKey(name, repository)
	if err != nil {
		return openapigit.SSHKey{}, err
	}
	_, err = s.execAuditedChange(ctx, `INSERT INTO git_ssh_keys(id,name,repository,public_key,key_envelope) VALUES ($1,$2,$3,$4,$5)`, key.ID, key.Name, key.Repository, key.PublicKey, sealed)
	return key, gitKeyError(err)
}

func (s *Storage) GitKeys(ctx context.Context, user int, admin bool, filter string, limit, offset int) ([]openapigit.SSHKey, int, error) {
	keys := []openapigit.SSHKey{}
	// Keep the count and page consistent even for an empty last page.
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	const from = ` FROM git_ssh_keys WHERE strpos(lower(name),lower($1))>0 AND ($2 OR id IN (SELECT key_id FROM effective_git_key_access WHERE user_id=$3))`
	var total int
	if err = tx.GetContext(ctx, &total, "SELECT count(*)"+from, filter, admin, user); err != nil {
		return nil, 0, err
	}
	err = tx.SelectContext(ctx, &keys, "SELECT id,name,repository,public_key"+from+" ORDER BY lower(name),id LIMIT $4 OFFSET $5", filter, admin, user, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return keys, total, tx.Commit()
}

func (s *Storage) RenameGitKey(ctx context.Context, id, name string) (openapigit.SSHKey, error) {
	if !openapigit.ValidKeyName(name) {
		return openapigit.SSHKey{}, openapigit.ErrKeyName
	}
	var key openapigit.SSHKey
	err := s.getAuditedChange(ctx, &key, `UPDATE git_ssh_keys SET name=$2 WHERE id=$1 RETURNING id,name,repository,public_key`, id, name)
	return key, gitKeyError(err)
}

func (s *Storage) DeleteGitKey(ctx context.Context, id string) error {
	var deleted string
	return gitKeyError(s.getAuditedChange(ctx, &deleted, "DELETE FROM git_ssh_keys WHERE id=$1 RETURNING id", id))
}
