CREATE TABLE rest_scenarios (
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name text NOT NULL,
    state text NOT NULL DEFAULT 'Started',
    stub_count integer NOT NULL DEFAULT 1 CHECK (stub_count >= 0),
    PRIMARY KEY (project_id, name)
);

CREATE FUNCTION track_rest_scenario() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    previous_name text;
    next_name text;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        previous_name := OLD.request_conditions #>> '{scenario,name}';
    END IF;
    IF TG_OP <> 'DELETE' THEN
        next_name := NEW.request_conditions #>> '{scenario,name}';
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.project_id = NEW.project_id AND previous_name IS NOT DISTINCT FROM next_name THEN
        RETURN NULL;
    END IF;
    IF previous_name IS NOT NULL THEN
        UPDATE rest_scenarios SET stub_count = stub_count - 1 WHERE project_id = OLD.project_id AND name = previous_name;
        DELETE FROM rest_scenarios WHERE project_id = OLD.project_id AND name = previous_name AND stub_count = 0;
    END IF;
    IF next_name IS NOT NULL THEN
        INSERT INTO rest_scenarios (project_id, name) VALUES (NEW.project_id, next_name)
        ON CONFLICT (project_id, name) DO UPDATE SET stub_count = rest_scenarios.stub_count + 1;
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER rest_stub_scenario AFTER INSERT OR UPDATE OF request_conditions, project_id OR DELETE ON reststubs
FOR EACH ROW EXECUTE FUNCTION track_rest_scenario();

INSERT INTO rest_scenarios (project_id, name, stub_count)
SELECT project_id, request_conditions #>> '{scenario,name}', count(*)
FROM reststubs WHERE request_conditions #>> '{scenario,name}' IS NOT NULL
GROUP BY project_id, request_conditions #>> '{scenario,name}';
