ALTER TABLE reststubs ADD COLUMN response_sequence text NOT NULL DEFAULT '[]';
ALTER TABLE reststubs ADD COLUMN response_sequence_index bigint NOT NULL DEFAULT 0;
