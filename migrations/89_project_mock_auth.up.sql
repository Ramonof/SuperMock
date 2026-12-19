CREATE TABLE project_mock_auth (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('basic')),
    username text NOT NULL,
    secret text NOT NULL CHECK (secret <> '')
);
CREATE TRIGGER audit_mock_auth AFTER INSERT OR UPDATE OR DELETE ON project_mock_auth
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Mock authentication','kind','username','secret');
