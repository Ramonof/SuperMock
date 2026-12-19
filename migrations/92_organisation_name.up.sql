ALTER TABLE audit_export_identity ADD COLUMN organisation_name text NOT NULL DEFAULT 'SuperMock'
    CHECK (length(btrim(organisation_name)) BETWEEN 1 AND 120 AND organisation_name !~ '[[:cntrl:]]');
