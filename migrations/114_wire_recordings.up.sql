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
        EXECUTE format($ddl$ALTER TABLE %1$I.project_proxy_recording
            ADD COLUMN wire_options text NOT NULL DEFAULT '' CHECK (octet_length(wire_options)<=65536);
        CREATE TABLE %1$I.wire_recording_captures (
            id bigserial PRIMARY KEY,
            session_id bigint NOT NULL REFERENCES %1$I.project_proxy_recording(session_id) ON DELETE CASCADE,
            mapping bytea NOT NULL CHECK (octet_length(mapping) BETWEEN 1 AND 33554432)
        );
        CREATE INDEX ON %1$I.wire_recording_captures(session_id,id)$ddl$, target);
    END LOOP;
END
$change$;
