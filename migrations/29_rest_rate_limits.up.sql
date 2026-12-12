CREATE TABLE rest_rate_limits (
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name text NOT NULL,
    rate integer NOT NULL CHECK (rate > 0),
    unit text NOT NULL CHECK (unit IN ('nanoseconds','microseconds','milliseconds','seconds','minutes','hours','days')),
    burst integer NOT NULL CHECK (burst >= 0),
    is_default boolean NOT NULL DEFAULT false,
    tokens double precision,
    sampled_at timestamptz,
    PRIMARY KEY (project_id, name)
);
CREATE UNIQUE INDEX rest_rate_limits_default ON rest_rate_limits(project_id) WHERE is_default;
ALTER TABLE reststubs ADD COLUMN rate_limit_name text,
    ADD CONSTRAINT reststubs_rate_limit_fk FOREIGN KEY (project_id, rate_limit_name)
    REFERENCES rest_rate_limits(project_id, name) ON DELETE SET NULL (rate_limit_name);

-- Called after the stub has matched, in the scenario/sequence transaction.
-- Database time and a per-bucket lock keep admission consistent across servers.
CREATE FUNCTION take_rest_rate_limit(p_project integer, p_name text) RETURNS integer
LANGUAGE plpgsql AS $$
DECLARE
    bucket rest_rate_limits%ROWTYPE;
    sampled timestamptz;
    per_second double precision;
    capacity double precision;
    available double precision;
BEGIN
    SELECT * INTO bucket FROM rest_rate_limits
    WHERE project_id=p_project AND (name=p_name OR (p_name IS NULL AND is_default))
    FOR UPDATE;
    IF NOT FOUND THEN RETURN 0; END IF;
    sampled := clock_timestamp();
    per_second := bucket.rate::double precision / CASE bucket.unit
        WHEN 'nanoseconds' THEN 0.000000001 WHEN 'microseconds' THEN 0.000001
        WHEN 'milliseconds' THEN 0.001 WHEN 'seconds' THEN 1
        WHEN 'minutes' THEN 60 WHEN 'hours' THEN 3600 WHEN 'days' THEN 86400 END;
    capacity := 1.0 + bucket.burst;
    available := capacity;
    IF bucket.sampled_at IS NOT NULL THEN
        sampled := greatest(sampled, bucket.sampled_at);
        available := least(capacity, bucket.tokens + extract(epoch FROM sampled-bucket.sampled_at) * per_second);
    END IF;
    IF available < 1 THEN RETURN greatest(1, ceil((1-available)/per_second)::integer); END IF;
    UPDATE rest_rate_limits SET tokens=available-1, sampled_at=sampled
    WHERE project_id=p_project AND name=bucket.name;
    RETURN 0;
END;
$$;
