CREATE TABLE rest_request_logs (
    id bigserial PRIMARY KEY,
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    stub_id integer REFERENCES reststubs(id) ON DELETE SET NULL,
    method text NOT NULL,
    path text NOT NULL,
    status integer NOT NULL,
    matched boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX rest_request_logs_project_created_idx ON rest_request_logs(project_id, created_at DESC);
