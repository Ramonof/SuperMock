CREATE TABLE project_openapi_git (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    revision uuid NOT NULL DEFAULT gen_random_uuid(),
    repository text NOT NULL,
    branch text NOT NULL,
    file_path text NOT NULL,
    public_key text NOT NULL,
    key_envelope bytea NOT NULL,
    synced_digest text NOT NULL DEFAULT ''
);
