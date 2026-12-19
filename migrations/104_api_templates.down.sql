DO $$
DECLARE
    child text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        FOR child IN SELECT personal_schema FROM workspace_accounts WHERE personal_schema IS NOT NULL LOOP
            EXECUTE format('DROP TABLE %I.api_templates', child);
        END LOOP;
    END IF;
END $$;
DROP TABLE api_templates;
