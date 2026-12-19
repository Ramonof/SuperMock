-- Outstanding scoped links cannot be honoured by the earlier server.
DELETE FROM workspace_invitations WHERE team_id IS NOT NULL OR project_id IS NOT NULL;
ALTER TABLE workspace_invitations
    DROP COLUMN project_role, DROP COLUMN project_id,
    DROP COLUMN team_role, DROP COLUMN team_id;
