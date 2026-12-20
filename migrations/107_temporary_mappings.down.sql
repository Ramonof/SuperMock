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
        EXECUTE format($ddl$
            -- Do not silently promote temporary responses or discard defaults.
            LOCK TABLE %1$I.reststubs IN ACCESS EXCLUSIVE MODE;
            DO $guard$
            BEGIN
                IF EXISTS(SELECT FROM %1$I.reststubs WHERE mapping_temporary)
                    OR EXISTS(SELECT FROM %1$I.rest_mapping_defaults) THEN
                    RAISE EXCEPTION 'Save or reset temporary mappings before downgrade';
                END IF;
            END $guard$;
            DROP TRIGGER track_mapping_default ON %1$I.reststubs;
            DROP FUNCTION %1$I.track_mapping_default();
            DROP TABLE %1$I.rest_mapping_defaults;
            ALTER TABLE %1$I.reststubs DROP COLUMN mapping_temporary;
        $ddl$, target);
    END LOOP;
END $$;
