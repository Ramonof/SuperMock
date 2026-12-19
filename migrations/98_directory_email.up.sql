ALTER TABLE users
    ADD COLUMN share_directory_email boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT directory_requires_email CHECK (NOT share_directory_email OR email_address <> '');
