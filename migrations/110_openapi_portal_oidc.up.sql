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
        EXECUTE format('ALTER TABLE %I.project_openapi_contracts ADD COLUMN portal_oidc boolean NOT NULL DEFAULT false', target);
        EXECUTE format('DROP TRIGGER audit_openapi_contract ON %I.project_openapi_contracts', target);
        EXECUTE format($ddl$CREATE TRIGGER audit_openapi_contract AFTER INSERT OR UPDATE OR DELETE ON %I.project_openapi_contracts
            FOR EACH ROW EXECUTE FUNCTION %I.record_project_resource_change('contract','OpenAPI','document','mode','validate_responses',
            'generate_stubs','generate_document','generate_defaults','public_documentation','portal_oidc')$ddl$, target, target);
    END LOOP;
END $$;
