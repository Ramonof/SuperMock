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
            ALTER TABLE %1$I.reststubs ADD COLUMN mapping_temporary boolean NOT NULL DEFAULT false;
            CREATE TABLE %1$I.rest_mapping_defaults (
                project_id integer NOT NULL REFERENCES %1$I.projects(id) ON DELETE CASCADE,
                mapping_uuid uuid NOT NULL,
                snapshot jsonb NOT NULL,
                PRIMARY KEY(project_id, mapping_uuid)
            );

            -- Store only displaced defaults. A second temporary edit must
            -- not replace the original, even after a delete and recreation.
            CREATE FUNCTION %1$I.track_mapping_default() RETURNS trigger LANGUAGE plpgsql AS $fn$
            BEGIN
                IF NEW.mapping_temporary THEN
                    IF TG_OP = 'UPDATE' AND NOT OLD.mapping_temporary THEN
                        INSERT INTO %1$I.rest_mapping_defaults(project_id, mapping_uuid, snapshot)
                            VALUES(OLD.project_id, OLD.mapping_uuid, to_jsonb(OLD) - 'response_sequence_index')
                            ON CONFLICT DO NOTHING;
                    END IF;
                ELSE
                    DELETE FROM %1$I.rest_mapping_defaults
                        WHERE project_id=NEW.project_id AND mapping_uuid=NEW.mapping_uuid;
                END IF;
                RETURN NULL;
            END $fn$;
            CREATE TRIGGER track_mapping_default AFTER INSERT OR UPDATE OF mapping_temporary
                ON %1$I.reststubs FOR EACH ROW EXECUTE FUNCTION %1$I.track_mapping_default();
        $ddl$, target);
    END LOOP;
END $$;
