DROP TRIGGER audit_journal_settings ON project_journal_capture;
CREATE TRIGGER audit_journal_settings AFTER INSERT OR UPDATE OR DELETE ON project_journal_capture
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Request journal',
    'record_bodies','header_names','query_names','cookie_names','record_url','record_origin','include_binary_bodies');
ALTER TABLE rest_request_logs DROP COLUMN webhook_messages;
ALTER TABLE project_journal_capture DROP COLUMN record_webhook_traffic;
