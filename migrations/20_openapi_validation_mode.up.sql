ALTER TABLE project_openapi_contracts ADD COLUMN mode text NOT NULL DEFAULT 'hard'
    CHECK (mode IN ('hard', 'soft'));
