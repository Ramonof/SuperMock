DELETE FROM grpc_protos WHERE descriptor_set_id IS NOT NULL;
ALTER TABLE grpc_protos DROP COLUMN descriptor_set_id;
DROP TABLE grpc_descriptor_sets;
