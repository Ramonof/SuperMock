ALTER TABLE reststubs
    ADD COLUMN response_status integer NOT NULL DEFAULT 200,
    ADD COLUMN response_headers text NOT NULL DEFAULT '{}';
