-- Keep historical identifiers even when the stub or its project is deleted.
CREATE TABLE stub_audit_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    project_id integer NOT NULL,
    protocol text NOT NULL CHECK (protocol IN ('REST', 'gRPC')),
    stub_id integer NOT NULL,
    stub_name text NOT NULL,
    action text NOT NULL CHECK (action IN ('created', 'updated', 'deleted')),
    changed_fields text[] NOT NULL DEFAULT '{}',
    actor text
);
CREATE INDEX stub_audit_events_project_id_idx ON stub_audit_events(project_id, id DESC);

CREATE FUNCTION record_stub_audit_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    who text := NULLIF(current_setting('supermock.audit_actor', true), '');
    changed text[];
    previous jsonb;
    following jsonb;
BEGIN
    IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND OLD.project_id IS DISTINCT FROM NEW.project_id) THEN
        IF OLD.project_id IS NOT NULL THEN
            INSERT INTO stub_audit_events(project_id, protocol, stub_id, stub_name, action, actor)
            VALUES (OLD.project_id, TG_ARGV[0], OLD.id, OLD.name, 'deleted', who);
        END IF;
        IF TG_OP = 'DELETE' THEN RETURN NULL; END IF;
    END IF;
    IF NEW.project_id IS NULL THEN RETURN NULL; END IF;
    IF TG_OP = 'INSERT' OR OLD.project_id IS DISTINCT FROM NEW.project_id THEN
        INSERT INTO stub_audit_events(project_id, protocol, stub_id, stub_name, action, actor)
        VALUES (NEW.project_id, TG_ARGV[0], NEW.id, NEW.name, 'created', who);
    ELSE
        previous := to_jsonb(OLD) - 'response_sequence_index';
        following := to_jsonb(NEW) - 'response_sequence_index';
        SELECT array_agg(key ORDER BY key) INTO changed FROM jsonb_object_keys(following) AS key
        WHERE previous -> key IS DISTINCT FROM following -> key;
        IF changed IS NOT NULL THEN
            INSERT INTO stub_audit_events(project_id, protocol, stub_id, stub_name, action, changed_fields, actor)
            VALUES (NEW.project_id, TG_ARGV[0], NEW.id, NEW.name, 'updated', changed, who);
        END IF;
    END IF;
    RETURN NULL;
END $$;

-- Serving a sequenced response updates only its counter. Skip that hot path.
CREATE TRIGGER audit_rest_stub AFTER INSERT OR DELETE OR UPDATE OF
    name, project_id, path, method, type, response_body, response_status, response_headers,
    response_sequence, query_params, response_delay_ms, delay_distribution, chunked_delay,
    fault, rate_limit_name, priority, request_conditions ON reststubs
FOR EACH ROW EXECUTE FUNCTION record_stub_audit_event('REST');

CREATE TRIGGER audit_grpc_stub AFTER INSERT OR UPDATE OR DELETE ON grpc_stubs
FOR EACH ROW EXECUTE FUNCTION record_stub_audit_event('gRPC');
