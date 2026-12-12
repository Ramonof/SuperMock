CREATE TABLE dynamic_state_values (
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    context_name text NOT NULL CHECK (octet_length(context_name) <= 1024),
    state_key text NOT NULL CHECK (octet_length(state_key) BETWEEN 1 AND 1024),
    value text NOT NULL CHECK (octet_length(value) <= 1048576),
    PRIMARY KEY (project_id, context_name, state_key)
);
