package postgresql

import (
	"context"
	"fmt"

	"SuperStub/internal/audit"
	"SuperStub/internal/storage"
	"SuperStub/migrations"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// RemoveOrganisationMember preserves the local login while revoking every
// grant in the old organisation. Provisioning and revocation commit together.
func (s *Storage) RemoveOrganisationMember(ctx context.Context, actor, target int) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	role, err := lockWorkspaceMember(ctx, tx, actor, target)
	if err != nil {
		return err
	}
	if role != "user" {
		return storage.ErrConflict
	}

	var root, schema string
	if err = tx.QueryRowContext(ctx, `SELECT current_schema(), 'sm_personal_'||replace(gen_random_uuid()::text,'-','')`).Scan(&root, &schema); err != nil {
		return err
	}
	if err = initializePersonalWorkspace(ctx, tx, root, schema, target); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workspace_accounts SET personal_schema=$1 WHERE user_id=$2`, schema, target); err != nil {
		return err
	}
	if err = deleteWorkspaceLogin(ctx, tx, target); err != nil {
		return err
	}
	return tx.Commit()
}

func initializePersonalWorkspace(ctx context.Context, tx *sqlx.Tx, root, schema string, target int) error {
	namespace := pq.QuoteIdentifier(schema)
	installation := pq.QuoteIdentifier(root)
	if _, err := tx.ExecContext(ctx, `CREATE SCHEMA `+namespace+`; SET LOCAL search_path TO `+namespace+`; SET LOCAL supermock.audit_actor=''`); err != nil {
		return err
	}
	if err := migrations.InitializeWorkspace(ctx, tx.Tx); err != nil {
		return err
	}
	// Public URLs and gRPC metadata use numeric project IDs across all workspaces.
	// A single installation sequence prevents a private project shadowing another.
	statement := fmt.Sprintf(`
        ALTER TABLE projects ALTER COLUMN id SET DEFAULT nextval(%s::regclass);
        ALTER TABLE users ADD CONSTRAINT personal_owner CHECK (id=%d AND role='user');
        CREATE TRIGGER sync_project_route AFTER INSERT OR DELETE ON projects
            FOR EACH ROW EXECUTE FUNCTION %s.maintain_workspace_route('%d');
        CREATE TRIGGER sync_mock_hostname AFTER INSERT OR UPDATE OR DELETE ON mock_hostnames
            FOR EACH ROW EXECUTE FUNCTION %s.maintain_workspace_route();
        CREATE TRIGGER sync_personal_token AFTER INSERT OR UPDATE OR DELETE ON user_api_tokens
            FOR EACH ROW EXECUTE FUNCTION %s.maintain_personal_token();`,
		pq.QuoteLiteral(installation+".projects_id_seq"), target, installation, target, installation, installation)
	if _, err := tx.ExecContext(ctx, statement); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO users(id,username,password_hash,role,email_address,marketing_opt_in)
        SELECT id,username,password_hash,'user',email_address,marketing_opt_in FROM `+installation+`.users WHERE id=$1`, target); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL search_path TO `+installation); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `SELECT set_config('supermock.audit_actor',$1,true)`, audit.Actor(ctx))
	return err
}

func (s *Storage) WorkspaceForAccount(ctx context.Context, id int) (string, error) {
	var schema string
	err := s.db.GetContext(ctx, &schema, `SELECT coalesce(personal_schema,'') FROM workspace_accounts WHERE user_id=$1`, id)
	return schema, err
}

func (s *Storage) WorkspaceForProject(ctx context.Context, id int) (string, error) {
	var schema string
	err := s.db.GetContext(ctx, &schema, `SELECT coalesce(a.personal_schema,'') FROM workspace_project_routes r
        LEFT JOIN workspace_accounts a ON a.user_id=r.owner_id WHERE r.project_id=$1`, id)
	return schema, err
}
