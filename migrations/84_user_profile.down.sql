ALTER TABLE users
    DROP CONSTRAINT marketing_requires_email,
    DROP COLUMN marketing_opt_in,
    DROP COLUMN email_address;
