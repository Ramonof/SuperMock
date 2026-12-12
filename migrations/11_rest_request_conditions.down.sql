DROP INDEX reststubs_project_route_unique;
CREATE UNIQUE INDEX reststubs_project_route_unique ON reststubs (project_id, path, method, query_params, priority);
ALTER TABLE reststubs DROP COLUMN request_conditions;
