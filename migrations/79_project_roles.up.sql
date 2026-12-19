ALTER TABLE role_models DROP CONSTRAINT role_models_role_check;
UPDATE role_models SET role='write' WHERE role='user';
ALTER TABLE role_models ADD CONSTRAINT role_models_role_check CHECK (role IN ('read','write','admin'));

CREATE TABLE project_team_roles (
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    team_id integer NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('read','write','admin')),
    PRIMARY KEY(project_id,team_id)
);
CREATE INDEX project_team_roles_team ON project_team_roles(team_id);
CREATE TABLE project_workspace_roles (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('read','write','admin'))
);

CREATE VIEW effective_project_roles AS
    SELECT project_id,user_id,
        CASE WHEN bool_or(role='admin') THEN 'admin'
             WHEN bool_or(role='write') THEN 'write' ELSE 'read' END AS role
    FROM (
        SELECT project_id,user_id,role FROM role_models
        UNION ALL
        SELECT r.project_id,m.user_id,r.role FROM project_team_roles r JOIN team_members m USING(team_id)
        UNION ALL
        SELECT r.project_id,u.id,r.role FROM project_workspace_roles r CROSS JOIN users u
    ) AS grants
    GROUP BY project_id,user_id;
