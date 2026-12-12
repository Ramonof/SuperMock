CREATE TABLE project_proxy_recording (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    session_id bigserial NOT NULL UNIQUE,
    target text NOT NULL
);
