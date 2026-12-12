CREATE TABLE project_openapi_contracts (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    revision bigserial NOT NULL,
    document text NOT NULL
);
