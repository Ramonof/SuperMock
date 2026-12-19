-- A NULL project denotes the single workspace-wide destination. Existing
-- per-project deliveries keep separate checkpoints and immutable batches.
ALTER TABLE audit_destinations
    ALTER COLUMN project_id DROP NOT NULL,
    ADD COLUMN role_arn text,
    ADD COLUMN created_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN next_delivery_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN last_success timestamptz,
    ADD COLUMN last_error text,
    ADD COLUMN test_requested_at timestamptz,
    ADD COLUMN test_completed_at timestamptz,
    ADD COLUMN test_error text,
    ADD CONSTRAINT audit_scope CHECK ((project_id IS NULL) = (role_arn IS NOT NULL));
CREATE UNIQUE INDEX one_workspace_audit_destination ON audit_destinations ((true)) WHERE project_id IS NULL;
