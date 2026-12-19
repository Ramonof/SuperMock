CREATE TABLE audit_grant_details (
    event_id bigint PRIMARY KEY REFERENCES workspace_audit_events(id) ON DELETE CASCADE,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    subject_name text NOT NULL,
    permission text NOT NULL
);

-- ACL tables contain only identifiers and roles. Capture both sides of a
-- replacement in order, retaining the names even if objects are later removed.
CREATE FUNCTION record_grant_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    entry jsonb;
    operation text;
    kind text := TG_ARGV[0];
    resource text;
    label text;
    subject_kind text;
    subject_key text;
    subject_label text;
    permission_name text;
    fields text[];
    event bigint;
BEGIN
    IF TG_OP='UPDATE' AND OLD IS NOT DISTINCT FROM NEW THEN RETURN NULL; END IF;
    FOR entry,operation IN
        SELECT to_jsonb(OLD),'ACL_REVOKE' WHERE TG_OP<>'INSERT'
        UNION ALL SELECT to_jsonb(NEW),'ACL_GRANT' WHERE TG_OP<>'DELETE'
    LOOP
        fields := '{}';
        permission_name := entry->>'role';
        CASE kind
        WHEN 'TEAM' THEN
            resource := entry->>'team_id';
            SELECT name INTO label FROM teams WHERE id=resource::integer;
            permission_name := 'member';
            fields := ARRAY['members/' || (entry->>'user_id')];
        WHEN 'MOCK_API' THEN
            resource := entry->>'project_id';
            SELECT name INTO label FROM projects WHERE id=resource::integer;
        WHEN 'KEY' THEN
            resource := entry->>'key_id';
            SELECT name INTO label FROM git_ssh_keys WHERE id=resource::uuid;
            permission_name := 'use';
        WHEN 'DATA_SOURCE' THEN
            resource := entry->>'source_id';
            SELECT COALESCE(csv_name,database_name) INTO label FROM source_directory WHERE id=resource::integer;
        END CASE;

        IF entry->>'user_id' IS NOT NULL THEN
            subject_kind := 'USER';
            subject_key := entry->>'user_id';
            SELECT username INTO subject_label FROM users WHERE id=subject_key::integer;
        ELSIF entry->>'team_id' IS NOT NULL THEN
            subject_kind := 'TEAM';
            subject_key := entry->>'team_id';
            SELECT name INTO subject_label FROM teams WHERE id=subject_key::integer;
        ELSE
            subject_kind := 'ORGANISATION';
            SELECT instance_id::text,organisation_name INTO subject_key,subject_label FROM audit_export_identity;
        END IF;

        INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,changed_fields,actor)
        VALUES(kind,resource,COALESCE(label,kind || ' #' || resource),operation,fields,
               NULLIF(current_setting('supermock.audit_actor',true),'')) RETURNING id INTO event;
        INSERT INTO audit_grant_details(event_id,subject_type,subject_id,subject_name,permission)
        VALUES(event,subject_kind,subject_key,COALESCE(subject_label,subject_kind || ' #' || subject_key),permission_name);
    END LOOP;
    RETURN NULL;
END $$;

DROP TRIGGER workspace_members ON team_members;
CREATE TRIGGER workspace_members AFTER INSERT OR DELETE ON team_members
FOR EACH ROW EXECUTE FUNCTION record_grant_change('TEAM');
CREATE TRIGGER audit_direct_role AFTER INSERT OR UPDATE OR DELETE ON role_models
FOR EACH ROW EXECUTE FUNCTION record_grant_change('MOCK_API');
CREATE TRIGGER audit_team_role AFTER INSERT OR UPDATE OR DELETE ON project_team_roles
FOR EACH ROW EXECUTE FUNCTION record_grant_change('MOCK_API');
CREATE TRIGGER audit_workspace_role AFTER INSERT OR UPDATE OR DELETE ON project_workspace_roles
FOR EACH ROW EXECUTE FUNCTION record_grant_change('MOCK_API');
CREATE TRIGGER audit_source_role AFTER INSERT OR UPDATE OR DELETE ON source_roles
FOR EACH ROW EXECUTE FUNCTION record_grant_change('DATA_SOURCE');
CREATE TRIGGER audit_key_access AFTER INSERT OR DELETE ON git_key_access
FOR EACH ROW EXECUTE FUNCTION record_grant_change('KEY');
