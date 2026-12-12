ALTER TABLE reststubs ALTER CONSTRAINT reststubs_rate_limit_fk NOT DEFERRABLE;
ALTER TABLE reststubs DROP CONSTRAINT reststubs_project_route_unique, DROP CONSTRAINT reststubs_project_name_unique;
ALTER TABLE grpc_stubs DROP CONSTRAINT grpc_stubs_project_name_unique;
ALTER TABLE grpc_protos DROP CONSTRAINT grpc_protos_project_service_unique;
CREATE UNIQUE INDEX reststubs_project_route_unique ON reststubs
    (project_id,path,method,query_params,priority,sha256(jsonb_send(request_conditions)));
CREATE UNIQUE INDEX reststubs_project_name_unique ON reststubs(project_id,name);
CREATE UNIQUE INDEX grpc_stubs_project_name_unique ON grpc_stubs(project_id,name);
CREATE UNIQUE INDEX grpc_protos_project_service_unique ON grpc_protos(project_id,service_name);
