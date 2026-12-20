DO $change$
DECLARE
    schemas text[] := ARRAY[current_schema()::text];
    target text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        schemas := schemas || ARRAY(SELECT personal_schema::text FROM workspace_accounts WHERE personal_schema IS NOT NULL);
    END IF;
    FOREACH target IN ARRAY schemas LOOP
        EXECUTE format('CREATE TABLE %1$I.mock_api_descriptions (
            project_id integer PRIMARY KEY REFERENCES %1$I.projects(id) ON DELETE CASCADE,
            description text NOT NULL CHECK (length(description) BETWEEN 1 AND 4096)
        )', target);
    END LOOP;
END
$change$;
