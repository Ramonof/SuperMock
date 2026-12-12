CREATE TABLE project_chaos (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    settings jsonb NOT NULL CHECK (jsonb_typeof(settings) = 'object')
);
