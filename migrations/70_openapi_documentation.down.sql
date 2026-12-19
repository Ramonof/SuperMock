DROP TRIGGER audit_openapi_contract ON project_openapi_contracts;
CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON project_openapi_contracts
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('contract','OpenAPI','document','mode','validate_responses','generate_stubs','generate_document','generate_defaults');
ALTER TABLE project_openapi_contracts DROP COLUMN public_documentation;
