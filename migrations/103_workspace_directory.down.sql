-- Never discard a working login or silently rejoin a removed account.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workspace_accounts WHERE personal_schema IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot drop the workspace directory while personal workspaces exist';
    END IF;
END $$;
DROP FUNCTION maintain_personal_token();
DROP TABLE personal_token_routes;
DROP TRIGGER sync_mock_hostname ON mock_hostnames;
DROP TRIGGER sync_project_route ON projects;
DROP FUNCTION maintain_workspace_route();
DROP TABLE workspace_project_routes;
DROP TRIGGER sync_workspace_account ON users;
DROP FUNCTION maintain_workspace_account();
DROP TABLE workspace_accounts;
