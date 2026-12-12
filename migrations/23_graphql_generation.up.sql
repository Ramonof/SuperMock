ALTER TABLE project_graphql_schemas
    ADD COLUMN generation json NOT NULL DEFAULT '{}',
    ADD COLUMN revision bigserial NOT NULL;
