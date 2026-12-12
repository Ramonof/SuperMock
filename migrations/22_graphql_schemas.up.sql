CREATE TABLE project_graphql_schemas (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    document text NOT NULL
);
