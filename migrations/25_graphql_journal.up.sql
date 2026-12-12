ALTER TABLE project_graphql_schemas ADD COLUMN record_calls boolean NOT NULL DEFAULT false;
ALTER TABLE rest_request_logs ADD COLUMN graphql_capture bytea;
