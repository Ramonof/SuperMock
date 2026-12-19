package postgresql

import (
	"SuperStub/internal/domain/models"
	storageerrors "SuperStub/internal/storage"
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

func (storage *Storage) BootstrapAdmin(ctx context.Context, username, password string) error {
	tx, err := storage.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Provision each configured name once. Retain the marker even if that
	// account is later demoted or deleted by another administrator.
	var claimed string
	err = tx.GetContext(ctx, &claimed, `INSERT INTO workspace_bootstrap(username) VALUES ($1)
		ON CONFLICT DO NOTHING RETURNING username`, username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("claim bootstrap account: %w", err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash bootstrap admin password: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO users (username, password_hash, role)
		VALUES ($1, $2, 'admin') ON CONFLICT (username) DO NOTHING`, username, string(hash))
	if err != nil {
		return fmt.Errorf("create bootstrap admin: %w", err)
	}
	var role string
	if err := tx.GetContext(ctx, &role, `SELECT role FROM users WHERE username=$1`, username); err != nil {
		return fmt.Errorf("verify bootstrap admin: %w", err)
	}
	if role != "admin" {
		return fmt.Errorf("configured bootstrap account %q exists without admin role", username)
	}
	return tx.Commit()
}

func (storage *Storage) AuthenticateUser(ctx context.Context, username, password string) (models.User, error) {
	var user models.User
	err := storage.db.GetContext(ctx, &user, `SELECT id, username, password_hash, role FROM users WHERE username=$1`, username)
	if err != nil {
		return models.User{}, ErrInvalidCredentials
	}
	if len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return models.User{}, ErrInvalidCredentials
	}
	user.PasswordHash = ""
	return user, nil
}

func (storage *Storage) UserByID(ctx context.Context, userID int) (models.User, error) {
	var user models.User
	err := storage.db.GetContext(ctx, &user, `SELECT id, username, role FROM users WHERE id=$1`, userID)
	return user, err
}

func (storage *Storage) CreateUser(ctx context.Context, username, password, role string) (models.User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return models.User{}, fmt.Errorf("hash user password: %w", err)
	}
	var user models.User
	err = storage.getAuditedChange(ctx, &user, `INSERT INTO users (username, password_hash, role)
		VALUES ($1, $2, $3) RETURNING id, username, role`, username, string(hash), role)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return models.User{}, storageerrors.ErrConflict
		}
		return models.User{}, err
	}
	return user, nil
}

func (storage *Storage) ListUsers(ctx context.Context) ([]models.User, error) {
	users, _, err := storage.UserPage(ctx, "", 0, 0)
	return users, err
}

func (storage *Storage) AddProjectMember(ctx context.Context, projectID, userID int) error {
	_, err := storage.execAuditedChange(ctx, `INSERT INTO role_models (user_id, project_id, role)
		VALUES ($1, $2, 'write') ON CONFLICT (user_id, project_id) DO NOTHING`, userID, projectID)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}

func (storage *Storage) RemoveProjectMember(ctx context.Context, projectID, userID int) (int64, error) {
	result, err := storage.execAuditedChange(ctx, `DELETE FROM role_models WHERE project_id=$1 AND user_id=$2`, projectID, userID)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (storage *Storage) HasProjectAccess(ctx context.Context, userID, projectID int) (bool, error) {
	role, err := storage.ProjectRole(ctx, userID, projectID)
	return role != "", err
}

func (storage *Storage) GetProjectsForUser(ctx context.Context, userID int) ([]models.Project, error) {
	projects := []models.Project{}
	err := storage.db.SelectContext(ctx, &projects, `SELECT p.id, p.name, p.created_at
		FROM projects p JOIN effective_project_roles rm ON rm.project_id=p.id
		WHERE rm.user_id=$1 ORDER BY p.id`, userID)
	return projects, err
}

func (storage *Storage) CreateProjectForUser(ctx context.Context, project models.Project, userID int) (models.Project, error) {
	tx, err := storage.beginAuditedChange(ctx, nil)
	if err != nil {
		return models.Project{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowxContext(ctx, `INSERT INTO projects (name) VALUES ($1) RETURNING id, created_at`, project.Name).
		Scan(&project.ID, &project.CreatedAt)
	if err != nil {
		return models.Project{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO role_models (user_id, project_id, role) VALUES ($1, $2, 'admin')`, userID, project.ID); err != nil {
		return models.Project{}, err
	}
	if err := tx.Commit(); err != nil {
		return models.Project{}, err
	}
	return project, nil
}
