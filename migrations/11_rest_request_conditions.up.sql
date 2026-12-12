ALTER TABLE reststubs ADD COLUMN request_conditions jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(request_conditions) = 'object');
DROP INDEX reststubs_project_route_unique;
CREATE UNIQUE INDEX reststubs_project_route_unique ON reststubs
    (project_id, path, method, query_params, priority, sha256(jsonb_send(request_conditions)));
