-- Ordinary edits check uniqueness at the end of each statement. A project
-- restore can defer these checks while two retained assets exchange names/routes.
ALTER TABLE reststubs ADD CONSTRAINT reststubs_project_name_unique
    UNIQUE USING INDEX reststubs_project_name_unique DEFERRABLE INITIALLY IMMEDIATE;
ALTER TABLE grpc_stubs ADD CONSTRAINT grpc_stubs_project_name_unique
    UNIQUE USING INDEX grpc_stubs_project_name_unique DEFERRABLE INITIALLY IMMEDIATE;
ALTER TABLE grpc_protos ADD CONSTRAINT grpc_protos_project_service_unique
    UNIQUE USING INDEX grpc_protos_project_service_unique DEFERRABLE INITIALLY IMMEDIATE;
DROP INDEX reststubs_project_route_unique;
ALTER TABLE reststubs ADD CONSTRAINT reststubs_project_route_unique EXCLUDE USING btree
    (project_id WITH =, path WITH =, method WITH =, query_params WITH =, priority WITH =,
     (sha256(jsonb_send(request_conditions))) WITH =) DEFERRABLE INITIALLY IMMEDIATE;
ALTER TABLE reststubs ALTER CONSTRAINT reststubs_rate_limit_fk DEFERRABLE INITIALLY IMMEDIATE;
