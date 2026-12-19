-- The installation keeps globally unique login names and public routes.
-- Credentials, projects and ACLs live only in the account's own schema.
CREATE TABLE workspace_accounts (
    user_id integer PRIMARY KEY,
    username text NOT NULL UNIQUE,
    personal_schema text UNIQUE CHECK (personal_schema ~ '^sm_personal_[0-9a-f]{32}$')
);
INSERT INTO workspace_accounts(user_id, username) SELECT id, username FROM users;

CREATE FUNCTION maintain_workspace_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM workspace_accounts WHERE user_id=OLD.id AND personal_schema IS NULL;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO workspace_accounts(user_id,username) VALUES(NEW.id,NEW.username);
    ELSE
        UPDATE workspace_accounts SET username=NEW.username WHERE user_id=NEW.id;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER sync_workspace_account AFTER INSERT OR DELETE OR UPDATE OF username ON users
    FOR EACH ROW EXECUTE FUNCTION maintain_workspace_account();

CREATE TABLE workspace_project_routes (
    project_id integer PRIMARY KEY,
    owner_id integer REFERENCES workspace_accounts(user_id),
    hostname text UNIQUE
);
INSERT INTO workspace_project_routes(project_id, hostname)
    SELECT p.id,h.hostname FROM projects p LEFT JOIN mock_hostnames h ON h.project_id=p.id;
CREATE INDEX workspace_project_owner ON workspace_project_routes(owner_id) WHERE owner_id IS NOT NULL;

-- Triggers installed on personal schemas must always update the directory
-- in the installation schema, regardless of the caller's search path.
CREATE FUNCTION maintain_workspace_route() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_TABLE_NAME='projects' THEN
        IF TG_OP='INSERT' THEN
            INSERT INTO workspace_project_routes(project_id,owner_id) VALUES(NEW.id,TG_ARGV[0]::integer);
        ELSE
            DELETE FROM workspace_project_routes WHERE project_id=OLD.id;
        END IF;
    ELSIF TG_OP='DELETE' THEN
        UPDATE workspace_project_routes SET hostname=NULL WHERE project_id=OLD.project_id;
    ELSE
        UPDATE workspace_project_routes SET hostname=NEW.hostname WHERE project_id=NEW.project_id;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER sync_project_route AFTER INSERT OR DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION maintain_workspace_route();
CREATE TRIGGER sync_mock_hostname AFTER INSERT OR UPDATE OR DELETE ON mock_hostnames
    FOR EACH ROW EXECUTE FUNCTION maintain_workspace_route();

CREATE TABLE personal_token_routes (
    user_id integer PRIMARY KEY REFERENCES workspace_accounts(user_id),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash)=32)
);
CREATE FUNCTION maintain_personal_token() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        DELETE FROM personal_token_routes WHERE user_id=OLD.user_id;
    ELSE
        INSERT INTO personal_token_routes(user_id,token_hash) VALUES(NEW.user_id,NEW.token_hash)
        ON CONFLICT(user_id) DO UPDATE SET token_hash=excluded.token_hash;
    END IF;
    RETURN NULL;
END $$;
