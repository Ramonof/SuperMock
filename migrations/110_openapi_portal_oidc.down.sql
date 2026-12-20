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
        -- An older server cannot enforce SSO. Never turn a private portal into a public one.
        EXECUTE format('UPDATE %I.project_openapi_contracts SET public_documentation=false,revision=DEFAULT WHERE portal_oidc AND public_documentation', target);
        EXECUTE format('ALTER TABLE %I.project_openapi_contracts DROP COLUMN portal_oidc', target);
        EXECUTE format('DROP TRIGGER audit_openapi_contract ON %I.project_openapi_contracts', target);
        EXECUTE format($ddl$CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON %I.project_openapi_contracts
            FOR EACH ROW EXECUTE FUNCTION %I.record_project_resource_change('contract','OpenAPI','document','mode','validate_responses',
            'generate_stubs','generate_document','generate_defaults','public_documentation')$ddl$, target, target);
    END LOOP;
END $$;
