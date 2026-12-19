ALTER TABLE project_openapi_git
    ALTER COLUMN key_envelope DROP NOT NULL,
    ALTER COLUMN public_key DROP NOT NULL,
    ADD COLUMN key_id uuid,
    ADD CONSTRAINT project_git_key_ref FOREIGN KEY (key_id, repository)
        REFERENCES git_ssh_keys(id, repository) ON DELETE RESTRICT,
    ADD CONSTRAINT project_git_key_source CHECK (
        (key_id IS NULL AND key_envelope IS NOT NULL AND public_key IS NOT NULL)
        OR (key_id IS NOT NULL AND key_envelope IS NULL AND public_key IS NULL)
    );
CREATE INDEX project_git_key_uses ON project_openapi_git(key_id) WHERE key_id IS NOT NULL;
