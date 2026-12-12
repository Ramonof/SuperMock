ALTER TABLE project_journal_capture ADD COLUMN include_binary_bodies boolean NOT NULL DEFAULT false;
ALTER TABLE rest_request_logs ADD COLUMN binary_body bytea
    CHECK (binary_body IS NULL OR (request_body IS NULL AND octet_length(binary_body) BETWEEN 1 AND 1048576));
