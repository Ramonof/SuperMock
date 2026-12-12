DROP FUNCTION take_rest_rate_limit(integer, text);
ALTER TABLE reststubs DROP COLUMN rate_limit_name;
DROP TABLE rest_rate_limits;
