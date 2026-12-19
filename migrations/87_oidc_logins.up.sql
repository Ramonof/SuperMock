CREATE TABLE oidc_logins (
    state text COLLATE "C" PRIMARY KEY,
    challenge text COLLATE "C" NOT NULL,
    nonce text NOT NULL,
    issuer text COLLATE "C" NOT NULL,
    client_id text COLLATE "C" NOT NULL,
    redirect_uri text COLLATE "C" NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '5 minutes')
);
CREATE INDEX oidc_logins_expiry ON oidc_logins(expires_at);
