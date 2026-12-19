ALTER TABLE project_proxy_recording
    ADD COLUMN transformation_rules text NOT NULL DEFAULT ''
    CHECK (octet_length(transformation_rules) <= 65536);
