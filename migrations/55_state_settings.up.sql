CREATE TABLE project_state_settings (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    default_context_expression text NOT NULL CHECK (octet_length(default_context_expression) BETWEEN 1 AND 8192)
);
CREATE TRIGGER audit_state_settings AFTER INSERT OR UPDATE OR DELETE ON project_state_settings
    FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Dynamic state','default_context_expression');
CREATE TRIGGER version_asset AFTER INSERT OR DELETE OR UPDATE ON project_state_settings
    FOR EACH ROW EXECUTE FUNCTION capture_project_version('state_settings','','{}');
