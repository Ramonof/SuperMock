DO $$
DECLARE
    schemas text[] := ARRAY[current_schema()::text];
    target text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        schemas := schemas || ARRAY(SELECT personal_schema::text FROM workspace_accounts WHERE personal_schema IS NOT NULL);
    END IF;
    FOREACH target IN ARRAY schemas LOOP
        EXECUTE format('CREATE TABLE %I.project_serving_hosts (
            project_id integer PRIMARY KEY REFERENCES %I.projects(id) ON DELETE CASCADE,
            host_id text NOT NULL CHECK (length(host_id) BETWEEN 1 AND 63)
        )', target, target);
    END LOOP;
END $$;
