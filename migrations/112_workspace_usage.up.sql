DO $upgrade$
DECLARE
    schemas text[] := ARRAY[current_schema()::text];
    target text;
BEGIN
    IF to_regclass(format('%I.workspace_accounts', current_schema())) IS NOT NULL THEN
        LOCK TABLE workspace_accounts IN SHARE ROW EXCLUSIVE MODE;
        schemas := schemas || ARRAY(SELECT personal_schema::text FROM workspace_accounts WHERE personal_schema IS NOT NULL);
    END IF;
    FOREACH target IN ARRAY schemas LOOP
        -- Spread writes across buckets so unrelated requests do not all
        -- serialize on a single workspace-wide counter. No request data or
        -- project identifiers survive in the monthly totals.
        EXECUTE format($ddl$CREATE TABLE %I.workspace_usage (
            period_start date NOT NULL,
            bucket smallint NOT NULL,
            calls bigint NOT NULL DEFAULT 0,
            exports bigint NOT NULL DEFAULT 0,
            PRIMARY KEY (period_start, bucket)
        )$ddl$, target);
        EXECUTE format($ddl$CREATE FUNCTION %1$I.count_workspace_calls() RETURNS trigger
            LANGUAGE plpgsql AS $body$
            BEGIN
                INSERT INTO %1$I.workspace_usage AS u (period_start, bucket, calls)
                VALUES (date_trunc('month', NEW.created_at AT TIME ZONE 'UTC')::date, mod(NEW.id,32), 1)
                ON CONFLICT (period_start,bucket) DO UPDATE SET calls=u.calls+1;
                RETURN NULL;
            END
            $body$$ddl$, target);
        EXECUTE format($ddl$CREATE TRIGGER count_workspace_calls AFTER INSERT ON %1$I.rest_request_logs
            FOR EACH ROW WHEN (NEW.matched) EXECUTE FUNCTION %1$I.count_workspace_calls()$ddl$, target);
        -- CREATE TRIGGER has already locked out writers. Seed the current
        -- month once from retained journal rows in the same transaction.
        EXECUTE format($ddl$INSERT INTO %1$I.workspace_usage (period_start,bucket,calls)
            SELECT date_trunc('month', now() AT TIME ZONE 'UTC')::date,mod(id,32),count(*)
            FROM %1$I.rest_request_logs
            WHERE matched AND created_at >= date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'
              AND created_at < (date_trunc('month', now() AT TIME ZONE 'UTC') + interval '1 month') AT TIME ZONE 'UTC'
            GROUP BY mod(id,32)$ddl$, target);
    END LOOP;
END $upgrade$;
