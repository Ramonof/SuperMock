DROP TRIGGER audit_openapi_contract ON project_openapi_contracts;
CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON project_openapi_contracts
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('contract','OpenAPI','document','mode','validate_responses');
ALTER TABLE reststubs DROP COLUMN openapi_source_key, DROP COLUMN openapi_source_hash;
ALTER TABLE project_openapi_contracts DROP COLUMN generate_stubs;
