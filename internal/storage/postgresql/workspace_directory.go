package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// WorkspaceDirectory is used for login and dispatch only. Business handlers
// receive the selected Storage and cannot look up other workspaces' users.
type WorkspaceDirectory struct {
	*Storage
	dsn    string
	mu     sync.Mutex
	pools  map[string]*Storage
	closed bool
}

// EnableWorkspaces is called once before the installation starts serving.
func (s *Storage) EnableWorkspaces(dsn string) *WorkspaceDirectory {
	s.directory = &WorkspaceDirectory{Storage: s, dsn: dsn, pools: make(map[string]*Storage)}
	return s.directory
}

func (d *WorkspaceDirectory) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for _, s := range d.pools {
		_ = s.Close()
	}
}

var personalSchema = regexp.MustCompile(`^sm_personal_[0-9a-f]{32}$`)

func (s *Storage) PersonalWorkspace(ctx context.Context, schema string) (*Storage, error) {
	d := s.directory
	if d == nil || !personalSchema.MatchString(schema) {
		return nil, errors.New("invalid personal workspace")
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, sql.ErrConnDone
	}
	cached := d.pools[schema]
	d.mu.Unlock()
	if cached != nil {
		return cached, nil
	}

	dsn := d.dsn
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := pq.ParseURL(dsn)
		if err != nil {
			return nil, err
		}
		dsn = parsed
	}
	// Set the search path on every physical connection, with no fallback to
	// the installation. Never change the session of a shared connection.
	db, err := sqlx.Open("postgres", dsn+" search_path="+schema)
	if err != nil {
		return nil, err
	}
	db.SetMaxIdleConns(1)
	db.SetConnMaxIdleTime(time.Minute)
	var actual string
	if err = db.GetContext(ctx, &actual, "SELECT current_schema()"); err != nil || actual != schema {
		_ = db.Close()
		return nil, errors.New("personal workspace unavailable")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		_ = db.Close()
		return nil, sql.ErrConnDone
	}
	if existing := d.pools[schema]; existing != nil {
		_ = db.Close()
		return existing, nil
	}
	child := &Storage{db: db}
	d.pools[schema] = child
	return child, nil
}

func (s *Storage) ProjectWorkspace(ctx context.Context, id int) (*Storage, error) {
	if s.directory == nil {
		return s, nil
	}
	schema, err := s.WorkspaceForProject(ctx, id)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		return s, nil
	}
	return s.PersonalWorkspace(ctx, schema)
}

func (d *WorkspaceDirectory) account(ctx context.Context, id int) (*Storage, string, error) {
	schema, err := d.WorkspaceForAccount(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if schema == "" {
		return d.Storage, "", nil
	}
	child, err := d.PersonalWorkspace(ctx, schema)
	return child, schema, err
}

func (d *WorkspaceDirectory) AuthenticateUser(ctx context.Context, name, password string) (models.User, error) {
	var id int
	if err := d.db.GetContext(ctx, &id, `SELECT user_id FROM workspace_accounts WHERE username=$1`, name); err != nil {
		return models.User{}, ErrInvalidCredentials
	}
	store, schema, err := d.account(ctx, id)
	if err != nil {
		return models.User{}, err
	}
	user, err := store.AuthenticateUser(ctx, name, password)
	if err != nil || user.ID != id {
		return models.User{}, ErrInvalidCredentials
	}
	user.Workspace = schema
	return user, nil
}

func (d *WorkspaceDirectory) UserByID(ctx context.Context, id int) (models.User, error) {
	store, schema, err := d.account(ctx, id)
	if err != nil {
		return models.User{}, err
	}
	user, err := store.UserByID(ctx, id)
	user.Workspace = schema
	return user, err
}

func (d *WorkspaceDirectory) RecordLogin(ctx context.Context, id int, name string) error {
	store, _, err := d.account(ctx, id)
	if err != nil {
		return err
	}
	return store.RecordLogin(ctx, id, name)
}

func (d *WorkspaceDirectory) APITokenOwner(ctx context.Context, digest [32]byte) (models.APITokenOwner, error) {
	var id int
	err := d.db.GetContext(ctx, &id, `SELECT user_id FROM personal_token_routes WHERE token_hash=$1`, digest[:])
	if errors.Is(err, sql.ErrNoRows) {
		return d.Storage.APITokenOwner(ctx, digest)
	}
	if err != nil {
		return models.APITokenOwner{}, err
	}
	store, schema, err := d.account(ctx, id)
	if err != nil {
		return models.APITokenOwner{}, err
	}
	owner, err := store.APITokenOwner(ctx, digest)
	if err != nil || owner.ID != id || schema == "" {
		return models.APITokenOwner{}, sql.ErrNoRows
	}
	owner.Workspace = schema
	return owner, nil
}
