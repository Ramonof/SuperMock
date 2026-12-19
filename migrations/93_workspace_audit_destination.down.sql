-- Refuse to lose a configured destination or its pending upload.
ALTER TABLE audit_destinations ALTER COLUMN project_id SET NOT NULL;
DROP INDEX one_workspace_audit_destination;
ALTER TABLE audit_destinations DROP CONSTRAINT audit_scope,
    DROP COLUMN role_arn, DROP COLUMN created_at, DROP COLUMN next_delivery_at,
    DROP COLUMN last_success, DROP COLUMN last_error, DROP COLUMN test_requested_at,
    DROP COLUMN test_completed_at, DROP COLUMN test_error;
