DROP TRIGGER workspace_members ON team_members;
CREATE TRIGGER workspace_members AFTER INSERT OR DELETE ON team_members
FOR EACH ROW EXECUTE FUNCTION record_grant_change('TEAM');
DROP FUNCTION record_team_membership();
ALTER TABLE team_members DROP COLUMN role;
