ALTER TABLE grpc_stubs
    ADD COLUMN status_code smallint NOT NULL DEFAULT 0,
    ADD COLUMN status_reason text NOT NULL DEFAULT '',
    ADD CONSTRAINT grpc_stubs_status_valid CHECK (
        (status_code = 0 AND status_reason = '') OR
        (status_code BETWEEN 1 AND 16 AND btrim(status_reason) <> '')
    );
