CREATE TABLE git_key_access (
    key_id uuid NOT NULL REFERENCES git_ssh_keys(id) ON DELETE CASCADE,
    user_id int REFERENCES users(id) ON DELETE CASCADE,
    team_id int REFERENCES teams(id) ON DELETE CASCADE,
    CHECK (num_nonnulls(user_id,team_id)=1),
    UNIQUE (user_id,key_id),
    UNIQUE (team_id,key_id)
);
CREATE INDEX git_key_access_key ON git_key_access(key_id);
CREATE VIEW effective_git_key_access AS
    SELECT key_id,user_id FROM git_key_access WHERE user_id IS NOT NULL
    UNION
    SELECT a.key_id,m.user_id FROM git_key_access a JOIN team_members m USING(team_id);
