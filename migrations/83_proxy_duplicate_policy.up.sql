ALTER TABLE project_proxy_recording
    ADD COLUMN duplicate_policy text NOT NULL DEFAULT ''
    CHECK (duplicate_policy IN ('', 'ignore', 'overwrite', 'create_new', 'create_scenarios'));
