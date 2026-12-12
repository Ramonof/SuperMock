CREATE TABLE grpc_descriptor_fingerprints (
    descriptor_id integer PRIMARY KEY REFERENCES grpc_descriptor_sets(id) ON DELETE CASCADE,
    digest bytea NOT NULL
);
CREATE FUNCTION fingerprint_grpc_descriptor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO grpc_descriptor_fingerprints VALUES (NEW.id,sha256(NEW.contents))
    ON CONFLICT (descriptor_id) DO UPDATE SET digest=EXCLUDED.digest;
    RETURN NULL;
END $$;
CREATE TRIGGER fingerprint_descriptor AFTER INSERT OR UPDATE OF contents ON grpc_descriptor_sets
    FOR EACH ROW EXECUTE FUNCTION fingerprint_grpc_descriptor();
INSERT INTO grpc_descriptor_fingerprints SELECT id,sha256(contents) FROM grpc_descriptor_sets;
