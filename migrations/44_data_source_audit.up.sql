-- Share the event cursor with stub history, including rows recorded before this migration.
CREATE TABLE project_resource_audit_events (
    id bigint PRIMARY KEY DEFAULT nextval('stub_audit_events_id_seq'),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    project_id integer NOT NULL,
    resource_type text NOT NULL,
    resource_name text NOT NULL,
    action text NOT NULL CHECK (action IN ('created','updated','deleted')),
    changed_fields text[] NOT NULL DEFAULT '{}',
    actor text
);
CREATE INDEX project_resource_audit_project_id_idx ON project_resource_audit_events(project_id,id DESC);

CREATE VIEW project_audit_events AS
    SELECT id,occurred_at,project_id,'stub'::text AS resource_type,stub_name AS resource_name,
           protocol,stub_id,stub_name,action,changed_fields,actor FROM stub_audit_events
    UNION ALL
    SELECT id,occurred_at,project_id,resource_type,resource_name,
           NULL::text,NULL::integer,NULL::text,action,changed_fields,actor FROM project_resource_audit_events;

-- Arguments are resource type, fixed resource name (empty uses the row's name),
-- then the configuration columns whose changes are visible to users.
CREATE FUNCTION record_project_resource_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    who text := NULLIF(current_setting('supermock.audit_actor', true),'');
    old_name text := TG_ARGV[1];
    new_name text := TG_ARGV[1];
    previous jsonb;
    following jsonb;
    changed text[];
BEGIN
    IF TG_OP <> 'INSERT' AND old_name = '' THEN old_name := OLD.name; END IF;
    IF TG_OP <> 'DELETE' AND new_name = '' THEN new_name := NEW.name; END IF;
    IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND OLD.project_id <> NEW.project_id) THEN
        INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action,actor)
        VALUES(OLD.project_id,TG_ARGV[0],old_name,'deleted',who);
        IF TG_OP = 'DELETE' THEN RETURN NULL; END IF;
    END IF;
    IF TG_OP = 'INSERT' OR OLD.project_id <> NEW.project_id THEN
        INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action,actor)
        VALUES(NEW.project_id,TG_ARGV[0],new_name,'created',who);
    ELSE
        previous := to_jsonb(OLD);
        following := to_jsonb(NEW);
        SELECT array_agg(key ORDER BY key) INTO changed FROM unnest(TG_ARGV[2:TG_NARGS-1]) AS key
        WHERE previous -> key IS DISTINCT FROM following -> key;
        IF changed IS NOT NULL THEN
            INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action,changed_fields,actor)
            VALUES(NEW.project_id,TG_ARGV[0],new_name,'updated',changed,who);
        END IF;
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER audit_csv_source AFTER INSERT OR UPDATE OR DELETE ON project_csv_sources
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('data_source','','name','columns','row_count','contents');
