CREATE TABLE git_ssh_keys (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    repository text NOT NULL,
    public_key text NOT NULL,
    key_envelope bytea NOT NULL,
    UNIQUE (id, repository)
);
CREATE UNIQUE INDEX git_ssh_keys_name ON git_ssh_keys (lower(name));
