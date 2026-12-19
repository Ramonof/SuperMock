CREATE TABLE workspace_invitations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    sender_id integer NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    recipient text NOT NULL CHECK (octet_length(recipient) BETWEEN 1 AND 254),
    role text NOT NULL CHECK (role IN ('organisation_admin','organisation_member')),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash)=32),
    created timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '7 days')
);
CREATE UNIQUE INDEX workspace_pending_recipient ON workspace_invitations(lower(recipient));
CREATE INDEX workspace_invitation_expiry ON workspace_invitations(expires_at);

CREATE FUNCTION record_workspace_invitation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor,changed_fields)
    SELECT 'ORGANISATION',instance_id::text,organisation_name,'INVITE',
           NULLIF(current_setting('supermock.audit_actor',true),''),ARRAY['invitations/' || NEW.id] FROM audit_export_identity;
    RETURN NULL;
END $$;
CREATE TRIGGER workspace_invitation_created AFTER INSERT ON workspace_invitations
FOR EACH ROW EXECUTE FUNCTION record_workspace_invitation();
