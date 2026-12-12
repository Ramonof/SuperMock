ALTER TABLE project_journal_capture
    ADD COLUMN record_bodies boolean NOT NULL DEFAULT true,
    ADD COLUMN header_names text[] NOT NULL DEFAULT '{}',
    ADD COLUMN query_names text[] NOT NULL DEFAULT '{}';
ALTER TABLE rest_request_logs ADD COLUMN request_fields jsonb;
