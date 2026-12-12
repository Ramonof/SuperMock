ALTER TABLE grpc_stubs
    DROP CONSTRAINT grpc_stubs_status_valid,
    DROP COLUMN status_reason,
    DROP COLUMN status_code;
