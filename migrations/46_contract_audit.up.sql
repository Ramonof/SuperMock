CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON project_openapi_contracts
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('contract','OpenAPI','document','mode','validate_responses');

CREATE TRIGGER audit_graphql_schema AFTER INSERT OR UPDATE OR DELETE ON project_graphql_schemas
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('contract','GraphQL','document','federated','generation','record_calls','validation_mode');
