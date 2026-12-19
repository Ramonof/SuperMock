-- Preserve a grant on rename, but never transfer it to a newly created namesake.
CREATE TABLE source_directory (
    id serial PRIMARY KEY,
    project_id integer NOT NULL,
    csv_name text,
    database_name text,
    CHECK (num_nonnulls(csv_name, database_name) = 1),
    UNIQUE (project_id,csv_name),
    UNIQUE (project_id,database_name),
    FOREIGN KEY (project_id,csv_name) REFERENCES project_csv_sources(project_id,name) ON DELETE CASCADE ON UPDATE CASCADE,
    FOREIGN KEY (project_id,database_name) REFERENCES project_database_sources(project_id,name) ON DELETE CASCADE ON UPDATE CASCADE
);
INSERT INTO source_directory(project_id,csv_name) SELECT project_id,name FROM project_csv_sources;
INSERT INTO source_directory(project_id,database_name) SELECT project_id,name FROM project_database_sources;

CREATE TABLE source_roles (
    source_id integer NOT NULL REFERENCES source_directory(id) ON DELETE CASCADE,
    user_id integer REFERENCES users(id) ON DELETE CASCADE,
    team_id integer REFERENCES teams(id) ON DELETE CASCADE,
    CHECK (num_nonnulls(user_id,team_id) = 1),
    role text NOT NULL CHECK (role IN ('viewer','editor','admin')),
    UNIQUE (source_id,user_id),
    UNIQUE (source_id,team_id)
);
CREATE INDEX source_roles_user ON source_roles(user_id);
CREATE INDEX source_roles_team ON source_roles(team_id);

CREATE FUNCTION register_data_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE sid integer;
BEGIN
    INSERT INTO source_directory(project_id,csv_name,database_name)
    VALUES(NEW.project_id, CASE WHEN TG_ARGV[0]='csv' THEN NEW.name END, CASE WHEN TG_ARGV[0]='database' THEN NEW.name END)
    RETURNING id INTO sid;
    INSERT INTO source_roles(source_id,user_id,role)
    SELECT sid,id,'admin' FROM users WHERE username=NULLIF(current_setting('supermock.audit_actor',true),'');
    RETURN NEW;
END $$;
CREATE TRIGGER register_csv AFTER INSERT ON project_csv_sources FOR EACH ROW EXECUTE FUNCTION register_data_source('csv');
CREATE TRIGGER register_database AFTER INSERT ON project_database_sources FOR EACH ROW EXECUTE FUNCTION register_data_source('database');

CREATE VIEW effective_source_roles AS
    SELECT source_id, COALESCE(r.user_id,m.user_id) AS user_id,
        CASE WHEN bool_or(role='admin') THEN 'admin'
             WHEN bool_or(role='editor') THEN 'editor' ELSE 'viewer' END AS role
    FROM source_roles r LEFT JOIN team_members m ON m.team_id=r.team_id
    WHERE r.user_id IS NOT NULL OR m.user_id IS NOT NULL
    GROUP BY source_id,COALESCE(r.user_id,m.user_id);
