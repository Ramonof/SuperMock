CREATE TABLE project_csv_sources (
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name text NOT NULL,
    contents text NOT NULL,
    columns text[] NOT NULL,
    row_count integer NOT NULL CHECK (row_count >= 0),
    PRIMARY KEY (project_id, name)
);
