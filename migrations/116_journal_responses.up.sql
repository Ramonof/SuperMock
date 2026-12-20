DO $$
DECLARE
    schemas text[] := ARRAY[current_schema()::text];
    target text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        schemas := schemas || ARRAY(SELECT personal_schema::text FROM workspace_accounts WHERE personal_schema IS NOT NULL);
    END IF;
    FOREACH target IN ARRAY schemas LOOP
        EXECUTE format('ALTER TABLE %I.project_journal_capture ADD COLUMN record_responses boolean NOT NULL DEFAULT false', target);
        EXECUTE format('DROP TRIGGER audit_journal_settings ON %I.project_journal_capture', target);
        EXECUTE format($ddl$CREATE TRIGGER audit_journal_settings AFTER INSERT OR UPDATE OR DELETE ON %I.project_journal_capture
            FOR EACH ROW EXECUTE FUNCTION %I.record_project_resource_change('setting','Request journal',
            'record_bodies','header_names','query_names','cookie_names','record_url','record_origin',
            'include_binary_bodies','record_webhook_traffic','record_expression_output','record_client_ip','record_responses')$ddl$, target, target);
        EXECUTE format('ALTER TABLE %I.rest_request_logs ADD COLUMN recorded_response jsonb', target);
    END LOOP;
END $$;
