ALTER TABLE users ADD COLUMN username text;
ALTER TABLE users ADD COLUMN password_hash text;
ALTER TABLE users ADD COLUMN role text;

UPDATE users
SET username = COALESCE(NULLIF(username, ''), 'legacy-' || id::text),
    password_hash = COALESCE(password_hash, ''),
    role = COALESCE(role, 'user');

ALTER TABLE users ALTER COLUMN username SET NOT NULL;
ALTER TABLE users ALTER COLUMN password_hash SET NOT NULL;
ALTER TABLE users ALTER COLUMN role SET NOT NULL;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('admin', 'user'));
CREATE UNIQUE INDEX users_username_unique ON users (username);

UPDATE role_models SET role = 'user' WHERE role <> 'user';
DELETE FROM role_models a USING role_models b
WHERE a.user_id = b.user_id AND a.project_id = b.project_id AND a.id < b.id;
ALTER TABLE role_models ADD CONSTRAINT role_models_role_check CHECK (role = 'user');
CREATE UNIQUE INDEX role_models_user_project_unique ON role_models (user_id, project_id);

ALTER TABLE reststubs DROP CONSTRAINT IF EXISTS reststubs_name_key;
ALTER TABLE grpc_stubs DROP CONSTRAINT IF EXISTS grpc_stubs_name_key;
ALTER TABLE grpc_protos DROP CONSTRAINT IF EXISTS grpc_protos_service_name_key;
CREATE UNIQUE INDEX reststubs_project_name_unique ON reststubs (project_id, name);
CREATE UNIQUE INDEX grpc_stubs_project_name_unique ON grpc_stubs (project_id, name);
CREATE UNIQUE INDEX grpc_protos_project_service_unique ON grpc_protos (project_id, service_name);
CREATE INDEX rest_request_logs_retention_idx ON rest_request_logs (created_at);
