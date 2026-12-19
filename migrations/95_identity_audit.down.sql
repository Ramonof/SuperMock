DROP TRIGGER workspace_oidc ON oidc_links;
DROP TRIGGER workspace_tokens ON user_api_tokens;
DROP TRIGGER workspace_members ON team_members;
DROP FUNCTION record_identity_change();
DROP TRIGGER workspace_teams ON teams;
DROP TRIGGER workspace_users ON users;
CREATE OR REPLACE VIEW audit_delivery_events AS
    SELECT e.*, NULL::text AS workspace_entity_id FROM project_audit_events e
    UNION ALL
    SELECT id,occurred_at,NULL::integer,entity_type,entity_name,NULL::text,NULL::integer,
           NULL::text,action,'{}'::text[],actor,entity_id FROM workspace_audit_events;
ALTER TABLE workspace_audit_events DROP COLUMN changed_fields;
