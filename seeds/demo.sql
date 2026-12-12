INSERT INTO projects (name, created_at)
VALUES ('SuperMock Demo', now())
ON CONFLICT (name) DO NOTHING;

DO $seed$
BEGIN
    -- Seeding is an administrative batch. Serialize its route lookup and write
    -- so concurrent initializations and stub edits see the same five routes.
    LOCK TABLE reststubs IN SHARE ROW EXCLUSIVE MODE;
WITH demo_project AS (
    SELECT id
    FROM projects
    WHERE name = 'SuperMock Demo'
),
demo_stubs (
    name,
    path,
    method,
    type,
    response_body,
    response_status,
    response_headers,
    response_sequence,
    query_params,
    response_delay_ms
) AS (
    VALUES
        (
            'Demo - Get user',
            '/demo/users/{id}',
            'GET',
            'json',
            '{"id":"42","name":"Ada Lovelace","role":"admin"}',
            200,
            '{"Content-Type":"application/json"}',
            '[]',
            '{}',
            0
        ),
        (
            'Demo - Get user summary',
            '/demo/users/{id}',
            'GET',
            'json',
            '{"id":"42","name":"Ada Lovelace"}',
            200,
            '{"Content-Type":"application/json"}',
            '[]',
            '{"view":"summary"}',
            0
        ),
        (
            'Demo - Create user',
            '/demo/users',
            'POST',
            'json',
            '{"id":"101","created":true}',
            201,
            '{"Content-Type":"application/json"}',
            '[]',
            '{}',
            0
        ),
        (
            'Demo - Health check',
            '/demo/health',
            'GET',
            'text',
            'SuperMock demo is running',
            200,
            '{"Content-Type":"text/plain; charset=utf-8"}',
            '[]',
            '{}',
            0
        ),
        (
            'Demo - Rotating scenario',
            '/demo/scenario',
            'GET',
            'json',
            '{"stage":"ready"}',
            200,
            '{"Content-Type":"application/json"}',
            $sequence$[{"response_status":200,"response_body":"{\"stage\":\"ready\"}"},{"response_status":503,"response_body":"{\"stage\":\"temporarily_unavailable\"}"}]$sequence$,
            '{}',
            0
        )
)
MERGE INTO reststubs AS target
USING (SELECT demo_stubs.*, demo_project.id AS project_id FROM demo_stubs CROSS JOIN demo_project) AS seed
ON target.project_id=seed.project_id AND target.path=seed.path AND target.method=seed.method
    AND target.query_params=seed.query_params AND target.priority=5 AND target.request_conditions='{}'::jsonb
WHEN MATCHED THEN UPDATE SET
    name=seed.name, type=seed.type, response_body=seed.response_body, response_status=seed.response_status,
    response_headers=seed.response_headers, response_sequence=seed.response_sequence, response_sequence_index=0,
    response_delay_ms=seed.response_delay_ms
WHEN NOT MATCHED THEN INSERT
    (name,project_id,created_at,path,method,type,response_body,response_status,response_headers,response_sequence,query_params,response_delay_ms)
    VALUES(seed.name,seed.project_id,now(),seed.path,seed.method,seed.type,seed.response_body,seed.response_status,
        seed.response_headers,seed.response_sequence,seed.query_params,seed.response_delay_ms);
END $seed$;

SELECT id AS demo_project_id, name
FROM projects
WHERE name = 'SuperMock Demo';
