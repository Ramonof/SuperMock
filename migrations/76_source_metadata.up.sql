ALTER TABLE source_directory
    ADD COLUMN revision bigint NOT NULL DEFAULT 1,
    ADD COLUMN changed_at timestamptz;
-- Existing sources have no reliably recorded edit timestamp.
ALTER TABLE source_directory ALTER COLUMN changed_at SET DEFAULT clock_timestamp();

CREATE FUNCTION bump_source_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE source_directory SET revision=revision+1, changed_at=clock_timestamp()
    WHERE project_id=OLD.project_id
      AND CASE WHEN TG_ARGV[0]='csv' THEN csv_name ELSE database_name END = OLD.name;
    RETURN NEW;
END $$;
CREATE TRIGGER revise_csv BEFORE UPDATE ON project_csv_sources
    FOR EACH ROW WHEN (OLD IS DISTINCT FROM NEW) EXECUTE FUNCTION bump_source_revision('csv');
CREATE TRIGGER revise_database BEFORE UPDATE ON project_database_sources
    FOR EACH ROW WHEN (OLD IS DISTINCT FROM NEW) EXECUTE FUNCTION bump_source_revision('database');
