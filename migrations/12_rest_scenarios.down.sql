DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM rest_scenarios) THEN
        RAISE EXCEPTION 'Remove scenario rules from REST stubs before downgrading';
    END IF;
END $$;
DROP TRIGGER rest_stub_scenario ON reststubs;
DROP FUNCTION track_rest_scenario();
DROP TABLE rest_scenarios;
