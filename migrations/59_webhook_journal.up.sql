ALTER TABLE rest_request_logs ADD COLUMN webhook_trace uuid, ADD COLUMN webhook_events jsonb;
CREATE UNIQUE INDEX rest_request_logs_webhook_trace ON rest_request_logs (webhook_trace) WHERE webhook_trace IS NOT NULL;
