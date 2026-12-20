-- Annotations do not distinguish two otherwise identical request routes.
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
        EXECUTE format('ALTER TABLE %I.reststubs DROP CONSTRAINT reststubs_project_route_unique,
            ADD CONSTRAINT reststubs_project_route_unique EXCLUDE USING btree
            (project_id WITH =, path WITH =, method WITH =, query_params WITH =, priority WITH =,
             (sha256(jsonb_send(request_conditions - ''metadata''))) WITH =) DEFERRABLE INITIALLY IMMEDIATE', target);
    END LOOP;
END $$;
