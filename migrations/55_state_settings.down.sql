-- Remove only revisions introduced exclusively for this setting. Older
-- releases cannot resolve snapshots of a table that no longer exists.
WITH removed AS (DELETE FROM project_version_changes WHERE asset='state_settings' RETURNING version_id)
DELETE FROM project_versions v WHERE v.id IN (SELECT version_id FROM removed)
    AND NOT v.baseline AND NOT EXISTS (
        SELECT 1 FROM project_version_changes c WHERE c.version_id=v.id AND c.asset<>'state_settings'
    );
DROP TABLE project_state_settings;
