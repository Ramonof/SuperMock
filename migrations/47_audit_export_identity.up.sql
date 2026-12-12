CREATE TABLE audit_export_identity (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    instance_id uuid NOT NULL DEFAULT gen_random_uuid()
);
INSERT INTO audit_export_identity DEFAULT VALUES;
