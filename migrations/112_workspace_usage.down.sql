DO $upgrade$
DECLARE
    schemas text[] := ARRAY[current_schema()::text];
    target text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        schemas := schemas || ARRAY(SELECT personal_schema::text FROM workspace_accounts WHERE personal_schema IS NOT NULL);
    END IF;
    FOREACH target IN ARRAY schemas LOOP
        EXECUTE format('DROP TRIGGER count_workspace_calls ON %I.rest_request_logs', target);
        EXECUTE format('DROP FUNCTION %I.count_workspace_calls()', target);
        EXECUTE format('DROP TABLE %I.workspace_usage', target);
    END LOOP;
END $upgrade$;
