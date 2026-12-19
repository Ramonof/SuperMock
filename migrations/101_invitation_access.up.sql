-- A deleted resource revokes the entire invitation. Do not silently register
-- the recipient with only part of the access the sender selected.
ALTER TABLE workspace_invitations
    ADD COLUMN team_id integer REFERENCES teams(id) ON DELETE CASCADE,
    ADD COLUMN team_role text NOT NULL DEFAULT '',
    ADD COLUMN project_id integer REFERENCES projects(id) ON DELETE CASCADE,
    ADD COLUMN project_role text NOT NULL DEFAULT '',
    ADD CONSTRAINT invitation_team_access CHECK (
        (team_id IS NULL AND team_role='') OR
        (team_id IS NOT NULL AND team_role IN ('member','admin'))),
    ADD CONSTRAINT invitation_project_access CHECK (
        (project_id IS NULL AND project_role='') OR
        (project_id IS NOT NULL AND project_role IN ('read','write','admin')));
CREATE INDEX workspace_invitation_team ON workspace_invitations(team_id) WHERE team_id IS NOT NULL;
CREATE INDEX workspace_invitation_project ON workspace_invitations(project_id) WHERE project_id IS NOT NULL;
