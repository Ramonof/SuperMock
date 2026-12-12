INSERT INTO projects (name, created_at)
VALUES ('SuperMock Demo', now())
ON CONFLICT (name) DO NOTHING;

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
INSERT INTO reststubs (
    name,
    project_id,
    created_at,
    path,
    method,
    type,
    response_body,
    response_status,
    response_headers,
    response_sequence,
    query_params,
    response_delay_ms
)
SELECT
    demo_stubs.name,
    demo_project.id,
    now(),
    demo_stubs.path,
    demo_stubs.method,
    demo_stubs.type,
    demo_stubs.response_body,
    demo_stubs.response_status,
    demo_stubs.response_headers,
    demo_stubs.response_sequence,
    demo_stubs.query_params,
    demo_stubs.response_delay_ms
FROM demo_stubs
CROSS JOIN demo_project
ON CONFLICT (project_id, path, method, query_params, priority, sha256(jsonb_send(request_conditions))) DO UPDATE SET
    name = EXCLUDED.name,
    path = EXCLUDED.path,
    method = EXCLUDED.method,
    type = EXCLUDED.type,
    response_body = EXCLUDED.response_body,
    response_status = EXCLUDED.response_status,
    response_headers = EXCLUDED.response_headers,
    response_sequence = EXCLUDED.response_sequence,
    response_sequence_index = 0,
    query_params = EXCLUDED.query_params,
    response_delay_ms = EXCLUDED.response_delay_ms;

SELECT id AS demo_project_id, name
FROM projects
WHERE name = 'SuperMock Demo';
