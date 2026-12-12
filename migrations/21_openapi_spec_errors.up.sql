ALTER TABLE project_openapi_contracts
    DROP CONSTRAINT project_openapi_contracts_mode_check,
    ADD CONSTRAINT project_openapi_contracts_mode_check CHECK (mode IN ('hard', 'soft', 'hard-spec'));
