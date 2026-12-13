-- PostgreSQL refuses this downgrade while a MySQL connection still exists.
ALTER TABLE external_database_connections DROP CONSTRAINT external_database_connections_driver_check,
    ADD CONSTRAINT external_database_connections_driver_check CHECK (driver = 'postgresql');
