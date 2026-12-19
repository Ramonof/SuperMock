-- Signing credentials are not part of version snapshots or audit payloads.
CREATE TABLE project_mock_jwt (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    key_envelope bytea NOT NULL
);
