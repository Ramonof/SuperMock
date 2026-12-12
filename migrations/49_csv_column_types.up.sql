ALTER TABLE project_csv_sources ADD COLUMN column_types jsonb NOT NULL DEFAULT '{}';
DROP TRIGGER audit_csv_source ON project_csv_sources;
CREATE TRIGGER audit_csv_source AFTER INSERT OR UPDATE OR DELETE ON project_csv_sources
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('data_source','','name','columns','row_count','contents','column_types');
