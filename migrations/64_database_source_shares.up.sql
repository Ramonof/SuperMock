CREATE TABLE project_database_source_shares (
    project_id integer NOT NULL,
    name text NOT NULL,
    recipient_project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (project_id, name, recipient_project_id),
    FOREIGN KEY (project_id, name) REFERENCES project_database_sources(project_id, name) ON DELETE CASCADE ON UPDATE CASCADE,
    CHECK (project_id <> recipient_project_id)
);
CREATE INDEX database_shares_by_recipient ON project_database_source_shares(recipient_project_id);
CREATE FUNCTION record_database_source_share_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    share project_database_source_shares;
    action_name text;
BEGIN
    IF TG_OP = 'INSERT' THEN
        share := NEW;
        action_name := 'created';
    ELSE
        share := OLD;
        action_name := 'deleted';
    END IF;
    INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action,actor)
    VALUES (share.project_id,'database_source_share',format('%s -> project %s',share.name,share.recipient_project_id),
            action_name,NULLIF(current_setting('supermock.audit_actor',true),''));
    RETURN NULL;
END $$;
CREATE TRIGGER audit_database_source_share AFTER INSERT OR DELETE ON project_database_source_shares
    FOR EACH ROW EXECUTE FUNCTION record_database_source_share_change();
