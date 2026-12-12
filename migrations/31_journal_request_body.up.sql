CREATE TABLE project_journal_capture (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE
);
ALTER TABLE rest_request_logs ADD COLUMN request_body text;
