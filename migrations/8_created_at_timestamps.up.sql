CREATE FUNCTION supermock_parse_created_at(value text) RETURNS timestamptz
LANGUAGE plpgsql AS $$
BEGIN
    RETURN NULLIF(value, '')::timestamptz;
EXCEPTION WHEN OTHERS THEN
    RETURN now();
END;
$$;

DO $$
DECLARE
    v_table_name text;
    column_type text;
BEGIN
    FOREACH v_table_name IN ARRAY ARRAY['projects', 'reststubs', 'grpc_protos', 'grpc_stubs'] LOOP
        SELECT data_type INTO column_type
        FROM information_schema.columns AS c
        WHERE c.table_schema = current_schema()
          AND c.table_name = v_table_name
          AND c.column_name = 'created_at';

        IF column_type = 'text' THEN
            EXECUTE format(
                'ALTER TABLE %I ALTER COLUMN created_at TYPE timestamptz USING COALESCE(supermock_parse_created_at(created_at), now())',
                v_table_name
            );
        END IF;
        EXECUTE format('UPDATE %I SET created_at = now() WHERE created_at IS NULL', v_table_name);
        EXECUTE format('ALTER TABLE %I ALTER COLUMN created_at SET DEFAULT now()', v_table_name);
        EXECUTE format('ALTER TABLE %I ALTER COLUMN created_at SET NOT NULL', v_table_name);
    END LOOP;
END;
$$;

DROP FUNCTION supermock_parse_created_at(text);
