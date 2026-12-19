CREATE TABLE project_template_signing (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    envelope bytea NOT NULL
);
