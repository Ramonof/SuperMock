DROP VIEW effective_project_roles;
DROP TABLE project_workspace_roles;
DROP TABLE project_team_roles;
ALTER TABLE role_models DROP CONSTRAINT role_models_role_check;
-- The previous release cannot enforce read-only access. Never upgrade readers on rollback.
DELETE FROM role_models WHERE role='read';
UPDATE role_models SET role='user';
ALTER TABLE role_models ADD CONSTRAINT role_models_role_check CHECK (role='user');
