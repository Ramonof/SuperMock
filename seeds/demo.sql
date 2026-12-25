INSERT INTO projects (name, created_at)
VALUES ('SuperMock Demo', now())
ON CONFLICT (name) DO NOTHING;

DO $seed$
BEGIN
    -- Seeding is an administrative batch. Serialize its route lookup and write
    -- so concurrent initializations and stub edits see the same routes.
    LOCK TABLE reststubs IN SHARE ROW EXCLUSIVE MODE;

    -- Preserve custom names and reservations in both shared and personal workspaces.
    INSERT INTO mock_hostnames (project_id, hostname)
    SELECT id, 'demo' FROM projects
    WHERE name = 'SuperMock Demo'
      AND NOT EXISTS (SELECT 1 FROM workspace_project_routes WHERE hostname = 'demo')
    ON CONFLICT DO NOTHING;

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
    response_delay_ms,
    conditions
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
            0,
            '{}'::jsonb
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
            0,
            '{}'::jsonb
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
            0,
            '{}'::jsonb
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
            0,
            '{}'::jsonb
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
            0,
            '{}'::jsonb
        ),
        (
            'Demo - Confirm an order', '/demo/orders/{id}', 'POST', 'json',
            '{"status":"confirmed"}', 201, '{"Content-Type":"application/json"}', '[]', '{}', 0,
            '{"stateOperations":[{"operation":"SET","context":"demo.orders","key":"{{request.path.id}}","value":"confirmed"}]}'::jsonb
        ),
        (
            'Demo - Read order status', '/demo/orders/{id}', 'GET', 'template',
            '{"status":"{{#if (state request.path.id context=''demo.orders'')}}confirmed{{else}}pending{{/if}}"}',
            200, '{"Content-Type":"application/json"}', '[]', '{}', 0, '{}'::jsonb
        ),
        (
            'Demo - Reset an order', '/demo/orders/{id}', 'DELETE', 'json',
            '{"status":"pending"}', 200, '{"Content-Type":"application/json"}', '[]', '{}', 0,
            '{"stateOperations":[{"operation":"DELETE","context":"demo.orders","key":"{{request.path.id}}"}]}'::jsonb
        ),
        (
            'Demo - API directory', '/demo', 'GET', 'json',
            '{"sandboxes":"/sandboxes","catalog":"/sandboxes/catalog.json","order":"/demo/orders/42","methods":["POST","GET","DELETE"]}',
            200, '{"Content-Type":"application/json"}', '[]', '{}', 0, '{}'::jsonb
        )
)
MERGE INTO reststubs AS target
USING (SELECT demo_stubs.*, demo_project.id AS project_id FROM demo_stubs CROSS JOIN demo_project) AS seed
ON target.project_id=seed.project_id AND target.path=seed.path AND target.method=seed.method
    AND target.query_params=seed.query_params AND target.priority=5 AND target.request_conditions=seed.conditions
WHEN MATCHED THEN UPDATE SET
    name=seed.name, type=seed.type, response_body=seed.response_body, response_status=seed.response_status,
    response_headers=seed.response_headers, response_sequence=seed.response_sequence, response_sequence_index=0,
    response_delay_ms=seed.response_delay_ms
WHEN NOT MATCHED THEN INSERT
    (name,project_id,created_at,path,method,type,response_body,response_status,response_headers,response_sequence,query_params,response_delay_ms,request_conditions)
    VALUES(seed.name,seed.project_id,now(),seed.path,seed.method,seed.type,seed.response_body,seed.response_status,
        seed.response_headers,seed.response_sequence,seed.query_params,seed.response_delay_ms,seed.conditions);
END $seed$;

-- Install editable examples once. A pre-existing project with this name belongs to its owner.
DO $lab$
DECLARE
    lab_id integer;
BEGIN
    INSERT INTO projects (name, created_at) VALUES ('SuperMock Lab', now())
    ON CONFLICT (name) DO NOTHING RETURNING id INTO lab_id;
    IF lab_id IS NULL THEN
        RETURN;
    END IF;

    INSERT INTO project_csv_sources (project_id, name, contents, columns, row_count)
    VALUES (lab_id, 'products', E'sku,title,price\nA1,Tea,4\nB2,Coffee,6\n', ARRAY['sku','title','price'], 2);

    INSERT INTO rest_rate_limits (project_id, name, rate, unit, burst, is_default)
    VALUES (lab_id, 'lab-limit', 1, 'seconds', 1, false);

    INSERT INTO reststubs (name, project_id, created_at, path, method, type, response_body,
        response_status, response_headers, request_conditions, response_delay_ms, rate_limit_name)
    VALUES
      ('Lab - Products from CSV',lab_id,now(),'/lab/products','GET','template','{{{data.items}}}',200,
        '{"Content-Type":"application/json"}','{"dataSource":{"name":"products"},"metadata":{"suite":"catalogue"}}',0,NULL),
      ('Lab - Start checkout',lab_id,now(),'/lab/checkout','POST','json','{"state":"paid"}',201,
        '{"Content-Type":"application/json"}','{"scenario":{"name":"Checkout","requiredState":"Started","newState":"Paid"},"metadata":{"suite":"checkout"}}',0,NULL),
      ('Lab - Reset checkout',lab_id,now(),'/lab/checkout','DELETE','json','{"state":"ready"}',200,
        '{"Content-Type":"application/json"}','{"scenario":{"name":"Checkout","requiredState":"Paid","newState":"Started"},"metadata":{"suite":"checkout"}}',0,NULL),
      ('Lab - Throttle and delay',lab_id,now(),'/lab/limited','GET','json','{"accepted":true}',200,
        '{"Content-Type":"application/json"}','{"metadata":{"suite":"limits"}}',100,'lab-limit');

    INSERT INTO project_graphql_schemas (project_id, document)
    VALUES (lab_id,'type Product { sku: ID! title: String! } type Query { products: [Product!]! }');
    INSERT INTO project_openapi_contracts (project_id, document, public_documentation, mode)
    VALUES (lab_id,$spec$
    {
      "openapi":"3.0.3","info":{"title":"SuperMock Lab","version":"1.0.0"},
      "paths":{
        "/graphql":{
          "get":{"operationId":"queryGraph","responses":{"200":{"description":"GraphQL result"}}},
          "post":{"operationId":"postGraph","responses":{"200":{"description":"GraphQL result"}}}
        },
        "/lab/products":{"get":{"operationId":"listProducts","summary":"List CSV products","responses":{
          "200":{"description":"Catalogue","content":{"application/json":{"schema":{"type":"array","items":{"type":"object"}}}}}}}},
        "/lab/checkout":{
          "post":{"operationId":"pay","responses":{"201":{"description":"Checkout paid"}}},
          "delete":{"operationId":"resetCheckout","responses":{"200":{"description":"Checkout reset"}}}
        },
        "/lab/limited":{"get":{"operationId":"limited","responses":{
          "200":{"description":"Accepted"},"429":{"description":"Rate limited"}}}}
      }
    }$spec$,true,'soft');

    INSERT INTO grpc_protos (project_id,service_name,proto_file)
    VALUES (lab_id,'lab',$proto$syntax = "proto3";
package lab;
service Catalogue { rpc Get (Lookup) returns (Product); }
message Lookup { string sku = 1; }
message Product { string sku = 1; string title = 2; }$proto$);
    INSERT INTO grpc_stubs (name,project_id,created_at,path,response_body)
    VALUES ('Lab - Catalogue',lab_id,now(),'lab.Catalogue.Get','{"sku":"A1","title":"Tea"}');
END $lab$;

SELECT id AS demo_project_id, name
FROM projects
WHERE name = 'SuperMock Demo';
