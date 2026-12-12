package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jmoiron/sqlx"
)

type deletionDB struct {
	mu                    sync.Mutex
	queries               []string
	args                  [][]driver.NamedValue
	failOn                string
	committed, rolledBack bool
}
type deletionDriver struct{ state *deletionDB }
type deletionConn struct{ state *deletionDB }
type deletionTx struct{ state *deletionDB }

var deletionDriverID atomic.Uint64

func (d deletionDriver) Open(string) (driver.Conn, error) { return deletionConn{d.state}, nil }
func (c deletionConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare unsupported")
}
func (c deletionConn) Close() error              { return nil }
func (c deletionConn) Begin() (driver.Tx, error) { return deletionTx{c.state}, nil }
func (c deletionConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return deletionTx{c.state}, nil
}
func (c deletionConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.queries = append(c.state.queries, query)
	c.state.args = append(c.state.args, args)
	if c.state.failOn != "" && strings.Contains(query, c.state.failOn) {
		return nil, errors.New("injected SQL failure")
	}
	if strings.HasPrefix(query, "DELETE FROM projects") {
		return driver.RowsAffected(1), nil
	}
	return driver.RowsAffected(2), nil
}

func (c deletionConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if _, err := c.ExecContext(ctx, query, args); err != nil {
		return nil, err
	}
	return nil, sql.ErrNoRows
}

func TestUpdateRestStubIsScopedToItsProject(t *testing.T) {
	state := &deletionDB{}
	storage := newDeletionTestStorage(t, state)
	_, err := storage.UpdateStub(context.Background(), models.RestStub{ID: 8, ProjectId: 3, Name: "new"})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if len(state.queries) != 1 || len(state.args) != 1 {
		t.Fatalf("expected one update, got %#v", state.queries)
	}
	_, where, found := strings.Cut(state.queries[0], "WHERE ")
	var stubArg, projectArg int
	if _, err := fmt.Sscanf(where, "id=$%d AND project_id=$%d RETURNING *", &stubArg, &projectArg); !found || err != nil {
		t.Fatalf("update query is not project scoped: %s", where)
	}
	args := state.args[0]
	for _, binding := range []struct {
		position int
		value    int64
	}{{stubArg, 8}, {projectArg, 3}} {
		if binding.position < 1 || binding.position > len(args) || args[binding.position-1].Value != binding.value {
			t.Fatalf("expected $%d to bind %d, got %#v", binding.position, binding.value, args)
		}
	}
}
func (tx deletionTx) Commit() error   { tx.state.committed = true; return nil }
func (tx deletionTx) Rollback() error { tx.state.rolledBack = true; return nil }

func newDeletionTestStorage(t *testing.T, state *deletionDB) *Storage {
	t.Helper()
	name := fmt.Sprintf("project-delete-%d", deletionDriverID.Add(1))
	sql.Register(name, deletionDriver{state})
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Storage{db: sqlx.NewDb(db, "postgres")}
}
