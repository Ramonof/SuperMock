CREATE TABLE audit_destinations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id integer NOT NULL,
    bucket text NOT NULL,
    starts_at timestamptz NOT NULL DEFAULT (now() - interval '7 days'),
    pending_key text,
    pending_body bytea,
    pending_ids bigint[],
    UNIQUE(project_id, bucket)
);
CREATE TABLE delivered_audit_events (
    destination_id bigint NOT NULL REFERENCES audit_destinations(id) ON DELETE CASCADE,
    event_id bigint NOT NULL,
    PRIMARY KEY(destination_id, event_id)
);
