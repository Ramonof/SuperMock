DROP INDEX IF EXISTS grpc_protos_project_service_unique;
DROP INDEX IF EXISTS rest_request_logs_retention_idx;
DROP INDEX IF EXISTS grpc_stubs_project_name_unique;
DROP INDEX IF EXISTS reststubs_project_name_unique;
ALTER TABLE grpc_protos ADD CONSTRAINT grpc_protos_service_name_key UNIQUE (service_name);
ALTER TABLE grpc_stubs ADD CONSTRAINT grpc_stubs_name_key UNIQUE (name);
ALTER TABLE reststubs ADD CONSTRAINT reststubs_name_key UNIQUE (name);

DROP INDEX IF EXISTS role_models_user_project_unique;
ALTER TABLE role_models DROP CONSTRAINT IF EXISTS role_models_role_check;
DROP INDEX IF EXISTS users_username_unique;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users DROP COLUMN role;
ALTER TABLE users DROP COLUMN password_hash;
ALTER TABLE users DROP COLUMN username;
