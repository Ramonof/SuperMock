ALTER TABLE projects ALTER COLUMN created_at DROP NOT NULL, ALTER COLUMN created_at DROP DEFAULT, ALTER COLUMN created_at TYPE text USING created_at::text;
ALTER TABLE reststubs ALTER COLUMN created_at DROP NOT NULL, ALTER COLUMN created_at DROP DEFAULT, ALTER COLUMN created_at TYPE text USING created_at::text;
ALTER TABLE grpc_protos ALTER COLUMN created_at DROP NOT NULL, ALTER COLUMN created_at DROP DEFAULT, ALTER COLUMN created_at TYPE text USING created_at::text;
ALTER TABLE grpc_stubs ALTER COLUMN created_at DROP NOT NULL, ALTER COLUMN created_at DROP DEFAULT, ALTER COLUMN created_at TYPE text USING created_at::text;
