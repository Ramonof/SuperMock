CREATE TABLE project_response_delays (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    distribution jsonb NOT NULL CHECK (jsonb_typeof(distribution) = 'object')
);
