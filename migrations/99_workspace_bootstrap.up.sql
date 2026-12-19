-- Remember completed provisioning separately from live accounts so restarting
-- the server cannot undo a transfer of administrator rights.
CREATE TABLE workspace_bootstrap (
    username text PRIMARY KEY,
    provisioned_at timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION record_workspace_role() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    entry bigint;
    change text;
BEGIN
    IF OLD.role=NEW.role THEN RETURN NULL; END IF;
    FOREACH change IN ARRAY ARRAY['ACL_REVOKE','ACL_GRANT'] LOOP
        INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor)
        SELECT 'ORGANISATION',instance_id::text,organisation_name,change,
               NULLIF(current_setting('supermock.audit_actor',true),'') FROM audit_export_identity
        RETURNING id INTO entry;
        INSERT INTO audit_grant_details(event_id,subject_type,subject_id,subject_name,permission)
        VALUES(entry,'USER',NEW.id::text,NEW.username,
            CASE WHEN (CASE WHEN change='ACL_GRANT' THEN NEW.role ELSE OLD.role END)='admin'
            THEN 'organisation_admin' ELSE 'organisation_member' END);
    END LOOP;
    RETURN NULL;
END $$;
CREATE TRIGGER audit_organisation_role AFTER UPDATE OF role ON users
FOR EACH ROW EXECUTE FUNCTION record_workspace_role();
