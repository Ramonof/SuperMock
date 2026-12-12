DELETE FROM rest_request_logs WHERE grpc_code IS NOT NULL;
ALTER TABLE rest_request_logs DROP COLUMN grpc_stub_id, DROP COLUMN grpc_reason, DROP COLUMN grpc_code;
