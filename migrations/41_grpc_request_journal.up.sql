ALTER TABLE rest_request_logs
    ADD COLUMN grpc_code smallint CHECK (grpc_code BETWEEN 0 AND 16),
    ADD COLUMN grpc_reason text,
    ADD COLUMN grpc_stub_id int;
