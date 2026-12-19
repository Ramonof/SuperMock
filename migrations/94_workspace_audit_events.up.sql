-- Use the existing event sequence so IDs stay unique across the workspace.
CREATE TABLE workspace_audit_events (
    id bigint PRIMARY KEY DEFAULT nextval('stub_audit_events_id_seq'),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    entity_type text NOT NULL,
    entity_id text NOT NULL,
    entity_name text NOT NULL,
    action text NOT NULL,
    actor text
);

-- Project-scoped history never reads this view. Only the delivery worker
-- includes workspace events, with no synthetic project or project grant.
CREATE VIEW audit_delivery_events AS
    SELECT e.*, NULL::text AS workspace_entity_id FROM project_audit_events e
    UNION ALL
    SELECT id,occurred_at,NULL::integer,entity_type,entity_name,NULL::text,NULL::integer,
           NULL::text,action,'{}'::text[],actor,entity_id FROM workspace_audit_events;

-- Triggers specify only the public identifier and display-name columns.
-- Do not persist complete rows, including on deletion.
CREATE FUNCTION record_workspace_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    identifier text;
    display_name text;
    operation text := CASE TG_OP WHEN 'INSERT' THEN 'CREATE' WHEN 'DELETE' THEN 'DELETE' ELSE 'UPDATE' END;
    fields text := format('SELECT ($1).%I::text, ($1).%I::text', TG_ARGV[1], TG_ARGV[2]);
BEGIN
    IF TG_OP = 'DELETE' THEN
        EXECUTE fields INTO identifier,display_name USING OLD;
    ELSE
        IF TG_OP = 'UPDATE' AND OLD IS NOT DISTINCT FROM NEW THEN RETURN NULL; END IF;
        EXECUTE fields INTO identifier,display_name USING NEW;
    END IF;
    INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor)
    VALUES (TG_ARGV[0],identifier,display_name,operation,NULLIF(current_setting('supermock.audit_actor',true),''));
    RETURN NULL;
END $$;

CREATE TRIGGER workspace_projects AFTER INSERT OR UPDATE OF name OR DELETE ON projects
FOR EACH ROW EXECUTE FUNCTION record_workspace_change('MOCK_API','id','name');
CREATE TRIGGER workspace_identity AFTER UPDATE OF organisation_name ON audit_export_identity
FOR EACH ROW EXECUTE FUNCTION record_workspace_change('ORGANISATION','instance_id','organisation_name');
CREATE TRIGGER workspace_ssh_keys AFTER INSERT OR UPDATE OR DELETE ON git_ssh_keys
FOR EACH ROW EXECUTE FUNCTION record_workspace_change('KEY','id','name');
CREATE TRIGGER workspace_connections AFTER INSERT OR UPDATE OR DELETE ON external_database_connections
FOR EACH ROW EXECUTE FUNCTION record_workspace_change('DATABASE_CONNECTION','id','name');
CREATE TRIGGER workspace_destination_added AFTER INSERT ON audit_destinations
FOR EACH ROW WHEN (NEW.project_id IS NULL) EXECUTE FUNCTION record_workspace_change('S3_AUDIT_SINK','id','bucket');
CREATE TRIGGER workspace_destination_removed AFTER DELETE ON audit_destinations
FOR EACH ROW WHEN (OLD.project_id IS NULL) EXECUTE FUNCTION record_workspace_change('S3_AUDIT_SINK','id','bucket');

CREATE TRIGGER audit_openapi_git AFTER INSERT OR UPDATE OR DELETE ON project_openapi_git
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('openapi_git_integration','OpenAPI Git',
    'repository','branch','file_path','key_id','synced_digest');
