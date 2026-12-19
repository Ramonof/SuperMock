ALTER TABLE users
    ADD COLUMN email_address varchar(254) NOT NULL DEFAULT '',
    ADD COLUMN marketing_opt_in boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT marketing_requires_email CHECK (NOT marketing_opt_in OR email_address <> '');
