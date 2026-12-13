DROP TRIGGER audit_database_source ON project_database_sources;
CREATE TRIGGER audit_database_source AFTER INSERT OR UPDATE OR DELETE ON project_database_sources
    FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('database_source','','name','connection_id','schema_name','relation_name');
