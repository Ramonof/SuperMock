DO $$
DECLARE s record;
BEGIN
    FOR s IN SELECT * FROM project_version_sources() LOOP
        EXECUTE format('DROP TRIGGER version_asset ON %I',s.relation_name);
    END LOOP;
END $$;
DROP FUNCTION capture_project_version();
DROP FUNCTION record_project_version(integer,text,text,jsonb,jsonb);
DROP FUNCTION project_version_sources();
DROP TABLE project_version_changes;
DROP TABLE project_versions;
