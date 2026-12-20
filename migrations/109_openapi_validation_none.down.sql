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
        EXECUTE format('UPDATE %I.project_openapi_contracts SET mode = ''soft'', revision = DEFAULT WHERE mode = ''none''', target);
        EXECUTE format('ALTER TABLE %I.project_openapi_contracts
            DROP CONSTRAINT project_openapi_contracts_mode_check,
            ADD CONSTRAINT project_openapi_contracts_mode_check CHECK (mode IN (''hard'', ''soft'', ''hard-spec''))', target);
    END LOOP;
END $$;
