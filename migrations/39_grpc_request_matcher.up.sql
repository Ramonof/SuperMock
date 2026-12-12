ALTER TABLE grpc_stubs ADD COLUMN request_matcher jsonb
    CHECK (jsonb_typeof(request_matcher) = 'object');
CREATE INDEX grpc_stubs_method_lookup ON grpc_stubs(project_id, path, id);
