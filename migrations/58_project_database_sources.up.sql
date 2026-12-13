CREATE TABLE project_database_sources (
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name text NOT NULL,
    connection_id uuid NOT NULL REFERENCES external_database_connections(id) ON DELETE RESTRICT,
    schema_name text NOT NULL,
    relation_name text NOT NULL,
    PRIMARY KEY (project_id,name)
);
CREATE INDEX database_source_connection ON project_database_sources(connection_id);
CREATE TRIGGER audit_database_source AFTER INSERT OR UPDATE OR DELETE ON project_database_sources
    FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('database_source','','connection_id','schema_name','relation_name');
