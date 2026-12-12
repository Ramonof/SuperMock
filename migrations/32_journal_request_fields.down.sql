ALTER TABLE rest_request_logs DROP COLUMN request_fields;
DELETE FROM project_journal_capture WHERE NOT record_bodies;
ALTER TABLE project_journal_capture DROP COLUMN record_bodies, DROP COLUMN header_names, DROP COLUMN query_names;
