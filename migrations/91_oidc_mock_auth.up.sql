ALTER TABLE project_mock_auth
    ADD COLUMN issuer text NOT NULL DEFAULT '',
    ADD COLUMN audiences text[],
    DROP CONSTRAINT project_mock_auth_kind_check,
    DROP CONSTRAINT project_mock_auth_secret_check,
    ADD CONSTRAINT project_mock_auth_kind_check CHECK (
        (kind='basic' AND header_name='' AND username<>'' AND secret<>'' AND issuer='' AND audiences IS NULL) OR
        (kind='header' AND header_name<>'' AND username='' AND secret<>'' AND issuer='' AND audiences IS NULL) OR
        (kind='oidc' AND header_name<>'' AND username='' AND secret='' AND issuer<>'')
    );
DROP TRIGGER audit_mock_auth ON project_mock_auth;
CREATE TRIGGER audit_mock_auth AFTER INSERT OR UPDATE OR DELETE ON project_mock_auth
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Mock authentication','kind','username','secret','header_name','issuer','audiences');
