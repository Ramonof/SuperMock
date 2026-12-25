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

-- The embedded Petstore contract is also the source of the local responses.
DO $petstore$
DECLARE
    pid integer;
    spec jsonb := $api$
    {
        "openapi":"3.0.3",
        "info":{"title":"Swagger Petstore","version":"1.0.0","description":"Local examples. Writes return sample responses without persisting data."},
        "tags":[{"name":"pet"},{"name":"store"},{"name":"user"}],
        "paths":{},
        "components":{"schemas":{
            "Pet":{"type":"object","required":["name","photoUrls"],"properties":{"id":{"type":"integer"},"name":{"type":"string"},"photoUrls":{"type":"array","items":{"type":"string"}},"status":{"type":"string","enum":["available","pending","sold"]}}},
            "Order":{"type":"object","properties":{"id":{"type":"integer"},"petId":{"type":"integer"},"quantity":{"type":"integer"},"status":{"type":"string"},"complete":{"type":"boolean"}}},
            "User":{"type":"object","properties":{"id":{"type":"integer"},"username":{"type":"string"},"firstName":{"type":"string"},"lastName":{"type":"string"}}}
        }}
    }$api$;
    pet jsonb := '{"id":42,"name":"Pepper","photoUrls":[],"status":"available","tags":[{"id":1,"name":"friendly"}]}';
    customer jsonb := '{"id":7,"username":"sam","firstName":"Sam","lastName":"Lee"}';
    purchase jsonb := '{"id":10,"petId":42,"quantity":1,"status":"placed","complete":false}';
    ok jsonb := '{"message":"ok"}';
    endpoint record;
    operation jsonb;
    parameters jsonb;
    media jsonb;
    key text;
BEGIN
    INSERT INTO projects (name, created_at) VALUES ('Swagger Petstore', now())
    ON CONFLICT (name) DO NOTHING RETURNING id INTO pid;
    IF pid IS NULL THEN RETURN; END IF;

    FOR endpoint IN SELECT * FROM (VALUES
        ('/pet', 'POST', 'addPet', 'Add a pet', pet, 'Pet'),
        ('/pet', 'PUT', 'updatePet', 'Update a pet', pet, 'Pet'),
        ('/pet/findByStatus', 'GET', 'findPetsByStatus', 'Find pets by status', jsonb_build_array(pet), NULL),
        ('/pet/findByTags', 'GET', 'findPetsByTags', 'Find pets by tag', jsonb_build_array(pet), NULL),
        ('/pet/findByStatus/MultipleExamples', 'GET', 'statusExamples', 'Find pets by status with multiple examples', jsonb_build_array(pet), NULL),
        ('/pet/findByStatus/singleExample', 'GET', 'statusExample', 'Find pets by status with one example', jsonb_build_array(pet), NULL),
        ('/pet/{petId}', 'GET', 'getPetById', 'Find pet by ID', pet, NULL),
        ('/pet/{petId}', 'POST', 'updatePetWithForm', 'Update pet details', pet, NULL),
        ('/pet/{petId}', 'DELETE', 'deletePet', 'Delete a pet', ok, NULL),
        ('/pet/{petId}/uploadImage', 'POST', 'uploadFile', 'Upload a pet image', ok, NULL),
        ('/store/inventory', 'GET', 'getInventory', 'Count pets by status', '{"available":1,"pending":0,"sold":0}'::jsonb, NULL),
        ('/store/order', 'POST', 'placeOrder', 'Place an order', purchase, 'Order'),
        ('/store/order/{orderId}', 'GET', 'getOrderById', 'Find order by ID', purchase, NULL),
        ('/store/order/{orderId}', 'DELETE', 'deleteOrder', 'Delete an order', ok, NULL),
        ('/user', 'POST', 'createUser', 'Create a user', customer, 'User'),
        ('/user/createWithList', 'POST', 'createUsersWithListInput', 'Create users from a list', jsonb_build_array(customer), NULL),
        ('/user/login', 'GET', 'loginUser', 'Log in a sample user', ok, NULL),
        ('/user/logout', 'GET', 'logoutUser', 'Log out a sample user', ok, NULL),
        ('/user/{username}', 'GET', 'getUserByName', 'Find a user by name', customer, NULL),
        ('/user/{username}', 'PUT', 'updateUser', 'Update a user', customer, 'User'),
        ('/user/{username}', 'DELETE', 'deleteUser', 'Delete a user', ok, NULL)
    ) AS fixtures(path, method, op, title, body, input_type)
    LOOP
        parameters := '[]';
        key := substring(endpoint.path from '[{]([^}]+)[}]');
        IF key IS NOT NULL THEN
            parameters := jsonb_build_array(jsonb_build_object('name',key,'in','path','required',true,
                'schema',jsonb_build_object('type',CASE WHEN key='username' THEN 'string' ELSE 'integer' END)));
        ELSIF endpoint.path LIKE '/pet/findByStatus%' THEN
            parameters := '[{"name":"status","in":"query","required":true,"schema":{"type":"string","enum":["available","pending","sold"]},"example":"available"}]';
        ELSIF endpoint.op = 'findPetsByTags' THEN
            parameters := '[{"name":"tags","in":"query","schema":{"type":"string"},"example":"friendly"}]';
        END IF;
        IF endpoint.op = 'statusExamples' THEN
            media := jsonb_build_object('examples',jsonb_build_object('available',jsonb_build_object('value',endpoint.body),'sold','{"value":[]}'::jsonb));
        ELSE
            media := jsonb_build_object('example',endpoint.body);
        END IF;
        operation := jsonb_build_object('operationId',endpoint.op,'summary',endpoint.title,
            'tags',jsonb_build_array(split_part(endpoint.path,'/',2)),'parameters',parameters,
            'responses',jsonb_build_object('200',jsonb_build_object('description','Sample response',
                'content',jsonb_build_object('application/json',media))));
        IF endpoint.input_type IS NOT NULL THEN
            operation := operation || jsonb_build_object('requestBody',jsonb_build_object('required',true,
                'content',jsonb_build_object('application/json',jsonb_build_object('example',endpoint.body,
                    'schema',jsonb_build_object('$ref','#/components/schemas/' || endpoint.input_type)))));
        END IF;
        spec := jsonb_set(spec, ARRAY['paths',endpoint.path],
            COALESCE(spec->'paths'->endpoint.path,'{}') || jsonb_build_object(lower(endpoint.method),operation));
        INSERT INTO reststubs (name,project_id,created_at,path,method,type,response_body,response_status,response_headers)
        VALUES (endpoint.title,pid,now(),endpoint.path,endpoint.method,'json',endpoint.body::text,200,'{"Content-Type":"application/json"}');
    END LOOP;
    INSERT INTO reststubs (name,project_id,created_at,path,method,type,response_body,response_status,response_headers,request_conditions,priority)
    VALUES ('Find pets by status without results',pid,now(),'/pet/findByStatus/MultipleExamples','GET','json','[]',200,
        '{"Content-Type":"application/json"}','{"queryParameters":{"status":{"equalTo":"sold"}}}',1);
    INSERT INTO project_openapi_contracts (project_id,document,public_documentation,mode)
    VALUES (pid,jsonb_pretty(spec),true,'soft');
END $petstore$;

SELECT id AS demo_project_id, name
FROM projects
WHERE name = 'SuperMock Demo';
