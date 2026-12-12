DROP TRIGGER audit_grpc_stub ON grpc_stubs;
DROP TRIGGER audit_rest_stub ON reststubs;
DROP FUNCTION record_stub_audit_event();
DROP TABLE stub_audit_events;
