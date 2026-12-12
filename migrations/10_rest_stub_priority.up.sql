ALTER TABLE reststubs ADD COLUMN priority integer NOT NULL DEFAULT 5 CHECK (priority >= 1);
DROP INDEX reststubs_project_route_unique;
CREATE UNIQUE INDEX reststubs_project_route_unique ON reststubs (project_id, path, method, query_params, priority);
