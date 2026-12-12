ALTER TABLE project_graphql_schemas
    ADD COLUMN validation_mode text NOT NULL DEFAULT 'off'
    CHECK (validation_mode IN ('off','soft','hard'));
