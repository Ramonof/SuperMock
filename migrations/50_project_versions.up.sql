CREATE TABLE project_versions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id integer NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    transaction_id bigint NOT NULL DEFAULT txid_current(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    actor text,
    baseline boolean NOT NULL DEFAULT false,
    UNIQUE(project_id, transaction_id)
);
CREATE INDEX project_versions_page ON project_versions(project_id, id DESC);
CREATE TABLE project_version_changes (
    version_id bigint NOT NULL REFERENCES project_versions(id) ON DELETE CASCADE,
    asset text NOT NULL,
    asset_key text NOT NULL,
    previous jsonb,
    following jsonb,
    PRIMARY KEY(version_id, asset, asset_key)
);

-- Only editable API assets participate. Traffic, credentials, capture sessions
-- and data sources have independent lifecycles.
CREATE FUNCTION project_version_sources()
RETURNS TABLE (relation_name text, asset text, key_column text, excluded text[], update_columns text)
LANGUAGE sql IMMUTABLE AS $$
    VALUES
      ('reststubs','rest_stub','id',ARRAY['response_sequence_index'],
       'name,project_id,path,method,type,response_body,response_status,response_headers,response_sequence,query_params,response_delay_ms,delay_distribution,chunked_delay,fault,rate_limit_name,priority,request_conditions'),
      ('grpc_stubs','grpc_stub','id','{}',NULL),
      ('grpc_protos','grpc_proto','id','{}',NULL),
      ('grpc_descriptor_sets','grpc_descriptor','id','{}',NULL),
      ('rest_rate_limits','rate_limit','name',ARRAY['tokens','sampled_at'],'project_id,name,rate,unit,burst,is_default'),
      ('project_graphql_schemas','graphql',NULL,'{}',NULL),
      ('project_openapi_contracts','openapi',NULL,ARRAY['revision'],NULL),
      ('project_chaos','chaos',NULL,'{}',NULL),
      ('project_response_delays','delay',NULL,'{}',NULL),
      ('project_journal_capture','journal_settings',NULL,'{}',NULL)
$$;

CREATE FUNCTION record_project_version(p integer, kind text, k text, prior jsonb, next_state jsonb)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
    IF p IS NULL OR prior IS NOT DISTINCT FROM next_state THEN RETURN; END IF;
    -- Per-project ordering keeps version IDs in commit order even when separate
    -- transactions change unrelated assets. Rolled-back changes leave no history.
    PERFORM pg_advisory_xact_lock(1735290731,p);
    SELECT id INTO v FROM project_versions WHERE project_id=p AND transaction_id=txid_current();
    IF v IS NULL THEN
        INSERT INTO project_versions(project_id,actor)
        SELECT id,NULLIF(current_setting('supermock.audit_actor',true),'') FROM projects WHERE id=p
        RETURNING id INTO v;
        IF v IS NULL THEN RETURN; END IF;
    END IF;
    INSERT INTO project_version_changes VALUES(v,kind,k,prior,next_state)
    ON CONFLICT(version_id,asset,asset_key) DO UPDATE SET following=EXCLUDED.following;
    IF EXISTS (SELECT 1 FROM project_version_changes WHERE version_id=v AND asset=kind AND asset_key=k
               AND previous IS NOT DISTINCT FROM following) THEN
        DELETE FROM project_version_changes WHERE version_id=v AND asset=kind AND asset_key=k;
        DELETE FROM project_versions WHERE id=v AND NOT EXISTS (SELECT FROM project_version_changes WHERE version_id=v);
    END IF;
END $$;

CREATE FUNCTION capture_project_version() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE prior jsonb; next_state jsonb; old_key text; new_key text;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        prior := to_jsonb(OLD) - 'project_id' - TG_ARGV[2]::text[];
        old_key := COALESCE(prior->>TG_ARGV[1],'project');
    END IF;
    IF TG_OP <> 'DELETE' THEN
        next_state := to_jsonb(NEW) - 'project_id' - TG_ARGV[2]::text[];
        new_key := COALESCE(next_state->>TG_ARGV[1],'project');
    END IF;
    IF TG_OP = 'DELETE' OR (TG_OP='UPDATE' AND (OLD.project_id,old_key) IS DISTINCT FROM (NEW.project_id,new_key)) THEN
        PERFORM record_project_version(OLD.project_id,TG_ARGV[0],old_key,prior,NULL);
        prior := NULL;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        PERFORM record_project_version(NEW.project_id,TG_ARGV[0],new_key,prior,next_state);
    END IF;
    RETURN NULL;
END $$;

DO $$
DECLARE s record;
BEGIN
    LOCK TABLE projects IN SHARE ROW EXCLUSIVE MODE;
    FOR s IN SELECT * FROM project_version_sources() LOOP
        EXECUTE format('LOCK TABLE %I IN SHARE ROW EXCLUSIVE MODE',s.relation_name);
    END LOOP;
    INSERT INTO project_versions(project_id,baseline) SELECT id,true FROM projects;
    FOR s IN SELECT * FROM project_version_sources() LOOP
        EXECUTE format('CREATE TRIGGER version_asset AFTER INSERT OR DELETE OR UPDATE %s ON %I
            FOR EACH ROW EXECUTE FUNCTION capture_project_version(%L,%L,%L)',
            COALESCE('OF '||s.update_columns,''),s.relation_name,s.asset,COALESCE(s.key_column,''),s.excluded);
        EXECUTE format('INSERT INTO project_version_changes(version_id,asset,asset_key,following)
            SELECT v.id,$1,COALESCE(to_jsonb(a)->>$2,''project''),to_jsonb(a)-''project_id''-$3
            FROM %I a JOIN project_versions v ON v.project_id=a.project_id AND v.baseline',s.relation_name)
            USING s.asset,s.key_column,s.excluded;
    END LOOP;
END $$;
