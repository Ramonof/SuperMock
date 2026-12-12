DROP TRIGGER version_asset ON project_graphql_schemas;
CREATE TRIGGER version_asset AFTER INSERT OR DELETE OR UPDATE ON project_graphql_schemas
    FOR EACH ROW EXECUTE FUNCTION capture_project_version('graphql','','{revision}');
