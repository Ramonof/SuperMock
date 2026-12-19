-- Do not silently make protected projects public during a rollback.
ALTER TABLE project_mock_auth
    DROP CONSTRAINT project_mock_auth_kind_check,
    ADD CONSTRAINT project_mock_auth_kind_check CHECK (
        (kind='basic' AND header_name='' AND username<>'') OR
        (kind='header' AND header_name<>'' AND username='')
    ),
    ADD CONSTRAINT project_mock_auth_secret_check CHECK (secret <> ''),
    DROP COLUMN issuer,
    DROP COLUMN audiences;
DROP TRIGGER audit_mock_auth ON project_mock_auth;
CREATE TRIGGER audit_mock_auth AFTER INSERT OR UPDATE OR DELETE ON project_mock_auth
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Mock authentication','kind','username','secret','header_name');
