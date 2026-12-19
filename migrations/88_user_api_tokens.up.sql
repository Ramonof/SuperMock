CREATE TABLE user_api_tokens (
    user_id integer PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    id bigserial NOT NULL UNIQUE,
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    oidc_link_id bigint REFERENCES oidc_links(id) ON DELETE CASCADE
);
