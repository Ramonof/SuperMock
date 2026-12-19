-- Reject rollback while protected projects still depend on header matching.
ALTER TABLE project_mock_auth
    DROP CONSTRAINT project_mock_auth_kind_check,
    ADD CONSTRAINT project_mock_auth_kind_check CHECK (kind = 'basic'),
    DROP COLUMN header_name;
DROP TRIGGER audit_mock_auth ON project_mock_auth;
CREATE TRIGGER audit_mock_auth AFTER INSERT OR UPDATE OR DELETE ON project_mock_auth
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Mock authentication','kind','username','secret');
