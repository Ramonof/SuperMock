CREATE TABLE grpc_descriptor_sets (
    id serial PRIMARY KEY,
    project_id int NOT NULL UNIQUE REFERENCES projects(id) ON DELETE CASCADE,
    contents bytea NOT NULL
);
ALTER TABLE grpc_protos ADD COLUMN descriptor_set_id int REFERENCES grpc_descriptor_sets(id) ON DELETE CASCADE;
CREATE INDEX grpc_protos_descriptor_set ON grpc_protos(descriptor_set_id) WHERE descriptor_set_id IS NOT NULL;
