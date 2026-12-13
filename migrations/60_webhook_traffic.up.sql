ALTER TABLE project_journal_capture ADD COLUMN record_webhook_traffic boolean NOT NULL DEFAULT false;
ALTER TABLE rest_request_logs ADD COLUMN webhook_messages jsonb;
DROP TRIGGER audit_journal_settings ON project_journal_capture;
CREATE TRIGGER audit_journal_settings AFTER INSERT OR UPDATE OR DELETE ON project_journal_capture
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Request journal',
    'record_bodies','header_names','query_names','cookie_names','record_url','record_origin','include_binary_bodies','record_webhook_traffic');
