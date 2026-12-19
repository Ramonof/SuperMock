DROP TRIGGER revise_database ON project_database_sources;
DROP TRIGGER revise_csv ON project_csv_sources;
DROP FUNCTION bump_source_revision();
ALTER TABLE source_directory DROP COLUMN changed_at, DROP COLUMN revision;
