-- Keep the stable single-label name separate from the deployment's DNS suffix.
CREATE TABLE mock_hostnames (
    project_id integer PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    hostname text NOT NULL UNIQUE CHECK (
        length(hostname) BETWEEN 1 AND 63 AND
        hostname ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'
    )
);
