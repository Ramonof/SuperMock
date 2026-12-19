ALTER TABLE workspace_audit_events ADD COLUMN changed_fields text[] NOT NULL DEFAULT '{}';
CREATE OR REPLACE VIEW audit_delivery_events AS
    SELECT e.*, NULL::text AS workspace_entity_id FROM project_audit_events e
    UNION ALL
    SELECT id,occurred_at,NULL::integer,entity_type,entity_name,NULL::text,NULL::integer,
           NULL::text,action,changed_fields,actor,entity_id FROM workspace_audit_events;

CREATE TRIGGER workspace_users AFTER INSERT OR UPDATE OR DELETE ON users
FOR EACH ROW EXECUTE FUNCTION record_workspace_change('USER','id','username');
CREATE TRIGGER workspace_teams AFTER INSERT OR UPDATE OR DELETE ON teams
FOR EACH ROW EXECUTE FUNCTION record_workspace_change('TEAM','id','name');

CREATE FUNCTION record_identity_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    who text := NULLIF(current_setting('supermock.audit_actor',true),'');
    operation text := CASE TG_OP WHEN 'INSERT' THEN 'CREATE' WHEN 'DELETE' THEN 'DELETE' ELSE 'UPDATE' END;
    account integer := CASE WHEN TG_OP='DELETE' THEN OLD.user_id ELSE NEW.user_id END;
    team integer;
    token bigint;
    label text;
BEGIN
    IF TG_TABLE_NAME='team_members' THEN
        team := CASE WHEN TG_OP='DELETE' THEN OLD.team_id ELSE NEW.team_id END;
        SELECT name INTO label FROM teams WHERE id=team;
        INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor,changed_fields)
        VALUES('TEAM',team,COALESCE(label,'Team #' || team),
               CASE WHEN TG_OP='DELETE' THEN 'ACL_REVOKE' ELSE 'ACL_GRANT' END,who,ARRAY['members/' || account]);
    ELSIF TG_TABLE_NAME='user_api_tokens' THEN
        token := CASE WHEN TG_OP='DELETE' THEN OLD.id ELSE NEW.id END;
        INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor)
        VALUES('API_KEY',token,'API token for user #' || account,operation,who);
    ELSIF TG_TABLE_NAME='oidc_links' THEN
        SELECT username INTO label FROM users WHERE id=account;
        INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor,changed_fields)
        VALUES('USER',account,COALESCE(label,'User #' || account),'UPDATE',who,ARRAY['oidc_link']);
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER workspace_members AFTER INSERT OR DELETE ON team_members
FOR EACH ROW EXECUTE FUNCTION record_identity_change();
CREATE TRIGGER workspace_tokens AFTER INSERT OR UPDATE OR DELETE ON user_api_tokens
FOR EACH ROW EXECUTE FUNCTION record_identity_change();
CREATE TRIGGER workspace_oidc AFTER INSERT OR DELETE ON oidc_links
FOR EACH ROW EXECUTE FUNCTION record_identity_change();
