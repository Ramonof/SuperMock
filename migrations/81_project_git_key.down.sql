-- A shared key must never become a project-owned copy when downgrading.
DELETE FROM project_openapi_git WHERE key_id IS NOT NULL;
ALTER TABLE project_openapi_git
    DROP CONSTRAINT project_git_key_ref,
    DROP CONSTRAINT project_git_key_source,
    DROP COLUMN key_id,
    ALTER COLUMN key_envelope SET NOT NULL,
    ALTER COLUMN public_key SET NOT NULL;
