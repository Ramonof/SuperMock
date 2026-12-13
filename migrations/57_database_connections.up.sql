CREATE TABLE external_database_connections (
    id uuid PRIMARY KEY,
    name text NOT NULL UNIQUE,
    driver text NOT NULL CHECK (driver = 'postgresql'),
    host text NOT NULL,
    port integer NOT NULL CHECK (port BETWEEN 1 AND 65535),
    database_name text NOT NULL,
    username text NOT NULL,
    ssl_mode text NOT NULL CHECK (ssl_mode IN ('verify-full','disable')),
    password_envelope bytea NOT NULL
);
