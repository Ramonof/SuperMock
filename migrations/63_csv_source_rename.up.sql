ALTER TABLE project_csv_source_shares DROP CONSTRAINT project_csv_source_shares_project_id_name_fkey,
    ADD CONSTRAINT project_csv_source_shares_project_id_name_fkey FOREIGN KEY(project_id,name)
    REFERENCES project_csv_sources(project_id,name) ON DELETE CASCADE ON UPDATE CASCADE;
