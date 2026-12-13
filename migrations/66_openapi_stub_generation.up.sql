ALTER TABLE project_openapi_contracts ADD COLUMN generate_stubs boolean NOT NULL DEFAULT false;
ALTER TABLE reststubs ADD COLUMN openapi_source_key text, ADD COLUMN openapi_source_hash text;
CREATE UNIQUE INDEX reststubs_openapi_source_key ON reststubs(project_id,openapi_source_key)
    WHERE openapi_source_key IS NOT NULL;
DROP TRIGGER audit_openapi_contract ON project_openapi_contracts;
CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON project_openapi_contracts
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('contract','OpenAPI','document','mode','validate_responses','generate_stubs');
