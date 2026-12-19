CREATE TABLE api_templates (
    slug text PRIMARY KEY,
    summary jsonb NOT NULL,
    definition bytea NOT NULL,
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (summary->>'slug' = slug)
);

-- New personal workspaces run this migration on their own search path.
-- Existing ones are provisioned here when the installation is upgraded.
DO $$
DECLARE
    child text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        FOR child IN SELECT personal_schema FROM workspace_accounts WHERE personal_schema IS NOT NULL LOOP
            EXECUTE format('CREATE TABLE %I.api_templates (LIKE api_templates INCLUDING ALL)', child);
        END LOOP;
    END IF;
END $$;
