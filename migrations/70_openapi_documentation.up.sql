ALTER TABLE project_openapi_contracts ADD COLUMN public_documentation boolean NOT NULL DEFAULT false;
DROP TRIGGER audit_openapi_contract ON project_openapi_contracts;
CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON project_openapi_contracts
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('contract','OpenAPI','document','mode','validate_responses','generate_stubs','generate_document','generate_defaults','public_documentation');
