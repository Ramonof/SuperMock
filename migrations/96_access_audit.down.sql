DROP TRIGGER audit_key_access ON git_key_access;
DROP TRIGGER audit_source_role ON source_roles;
DROP TRIGGER audit_workspace_role ON project_workspace_roles;
DROP TRIGGER audit_team_role ON project_team_roles;
DROP TRIGGER audit_direct_role ON role_models;
DROP TRIGGER workspace_members ON team_members;
CREATE TRIGGER workspace_members AFTER INSERT OR DELETE ON team_members
FOR EACH ROW EXECUTE FUNCTION record_identity_change();
DROP FUNCTION record_grant_change();
DROP TABLE audit_grant_details;
