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
        EXECUTE format('ALTER TABLE %I.reststubs ADD COLUMN mapping_uuid uuid NOT NULL DEFAULT gen_random_uuid(),
            ADD CONSTRAINT reststubs_project_mapping_uuid UNIQUE(project_id, mapping_uuid)', target);
    END LOOP;
END $$;
