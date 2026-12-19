ALTER TABLE external_database_connections DROP CONSTRAINT external_database_connections_driver_check,
    ADD CONSTRAINT external_database_connections_driver_check CHECK (driver IN ('postgresql','mysql','sqlserver','oracle'));
