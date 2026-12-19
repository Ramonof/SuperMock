ALTER TABLE team_members ADD COLUMN role text NOT NULL DEFAULT 'member'
    CHECK (role IN ('member','admin'));

-- Existing teams stay under workspace administrator control. No existing
-- member is promoted implicitly.
CREATE FUNCTION record_team_membership() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    entry team_members%ROWTYPE;
    operation text;
    event bigint;
    team_name text;
    member_name text;
BEGIN
    IF TG_OP='UPDATE' AND OLD IS NOT DISTINCT FROM NEW THEN RETURN NULL; END IF;
    FOREACH operation IN ARRAY ARRAY['ACL_REVOKE','ACL_GRANT'] LOOP
        IF operation='ACL_REVOKE' THEN
            IF TG_OP='INSERT' THEN CONTINUE; END IF;
            entry := OLD;
        ELSE
            IF TG_OP='DELETE' THEN CONTINUE; END IF;
            entry := NEW;
        END IF;
        SELECT name INTO team_name FROM teams WHERE id=entry.team_id;
        SELECT username INTO member_name FROM users WHERE id=entry.user_id;
        INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor,changed_fields)
        VALUES('TEAM',entry.team_id,COALESCE(team_name,'TEAM #'||entry.team_id),operation,
            NULLIF(current_setting('supermock.audit_actor',true),''),ARRAY['members/'||entry.user_id])
        RETURNING id INTO event;
        INSERT INTO audit_grant_details(event_id,subject_type,subject_id,subject_name,permission)
        VALUES(event,'USER',entry.user_id,COALESCE(member_name,'USER #'||entry.user_id),entry.role);
    END LOOP;
    RETURN NULL;
END $$;

DROP TRIGGER workspace_members ON team_members;
CREATE TRIGGER workspace_members AFTER INSERT OR UPDATE OR DELETE ON team_members
FOR EACH ROW EXECUTE FUNCTION record_team_membership();
