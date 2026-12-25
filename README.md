# SuperMock

SuperMock is a local API mocking service. It stores REST and gRPC stubs in PostgreSQL and serves configured responses by project. The REST editor supports status codes, headers, JSON/text/Base64 bodies, response delays, rotating response sequences, path parameters, and query matching.

## Run with Docker Compose

1. Install Docker Desktop with Compose v2.
2. For manual startup, copy `.env.example` to `.env` or reuse your existing `test.env` by copying it to `.env`. Git ignores both local files. Set `AUTH_USER`, `AUTH_PASSWORD` and a private `AUTH_JWT_SECRET` of at least 32 characters before exposing the service.
3. Start the stack:

   ```sh
   docker compose up --build
   ```

Compose waits for PostgreSQL to become healthy, applies pending files from `migrations/`, then starts the API. Migration versions are recorded in `schema_migrations`; each `.down.sql` file rolls back its matching `.up.sql` migration. The UI is served at <http://localhost:5173>, the REST management API at <http://localhost:8080/api/v1>, and gRPC at `localhost:50051`.

PostgreSQL runs on the internal Compose network. For an existing volume, set `POSTGRES_IMAGE` to an image matching its major version before starting the stack. The default is `postgres:17-alpine`.

`CORS_ALLOWED_ORIGINS` is a comma-separated list of trusted UI origins. By default the API allows `http://localhost:5173` and `http://127.0.0.1:5173`. Request logs are kept indefinitely unless you set `LOG_RETENTION_DAYS` to a value from 1 to 3650. Cleanup runs at startup and every 24 hours across shared and personal workspaces.

## Start the demo

[SuperMock wiki](docs/wiki/README.md) · [Hands-on lab](docs/wiki/lab.md) · [Feature map](docs/frontend-coverage.md)

With Docker Compose v2, Go 1.26 or newer and Go Task installed, run the following command from the repository root on Windows, macOS or Linux.

```sh
task demo
```

Without Go Task, run `go run ./cmd/demo`. The command also creates `SuperMock Lab` with editable examples for gRPC, GraphQL, OpenAPI, CSV, scenarios, delays and rate limits. It also installs a local `Swagger Petstore` project with 21 OpenAPI operations, 22 HTTP stubs and a documentation portal. Existing projects with these names are left unchanged.

The demo keeps an existing `.env`. If it is missing, the demo copies `test.env` when available or generates credentials from `.env.example`.

The command starts PostgreSQL, applies pending migrations, inserts or refreshes a `SuperMock Demo` project with sample REST stubs, then builds and starts the API and UI. It is safe to run again; the seed rows are upserted. The sample routes demonstrate path parameters, query matching, JSON and text responses, and rotating responses. The database uses a named Docker volume so demo data survives container recreation.

Check [demo health](http://demo.mock.localhost:8080/demo/health) after startup. See the [demo guide](docs/demo.md) for other routes and the fallback if that hostname is already taken.

When the script finishes, it prints the demo project ID and example URLs. For a user response, try `/projects/<id>/demo/users/42`; adding `?view=summary` selects the query-specific stub. Call `/projects/<id>/demo/scenario` repeatedly to see the response sequence.

To apply migrations without starting the API:

```sh
docker compose up -d postgres
docker compose run --rm api-supemock-migrate
```

`golang-migrate` tracks applied versions in `schema_migrations`; rerunning `up` only applies pending migrations.

## Login and create a REST stub

The management API requires a bearer token. Log in with the values from `.env` (or your environment):

```sh
curl -sS http://localhost:8080/api/v1/login \
  -H 'Content-Type: application/json' \
  -d '{"user":"<AUTH_USER>","pwd":"<AUTH_PASSWORD>"}'
```

Use the returned `accessToken` in the `Authorization: Bearer <token>` header. Create a project with `POST /api/v1/projects`, then create a stub under that project's ID:

```sh
curl -sS http://localhost:8080/api/v1/projects/1/stub \
  -H 'Authorization: Bearer <token>' \
  -H 'Content-Type: application/json' \
  -d '{
    "name":"Get user",
    "path":"/users/{id}",
    "method":"GET",
    "type":"json",
    "response_body":"{\"id\":\"42\",\"name\":\"Ada\"}",
    "response_status":200,
    "response_headers":"{\"X-Mock\":\"true\"}",
    "response_delay_ms":0,
    "query_params":"{}",
    "response_sequence":"[]"
  }'
```

Call the mock route without the `/api/v1` management prefix:

```sh
curl -i 'http://localhost:8080/projects/1/users/42'
```

Routes are matched within a project by path and method. `{segment}` matches one path segment. `query_params` is a JSON string map of required query values; `{}` matches any query string. When several stubs match, the most specific path, exact method, then most specific query condition wins. `ANY` is supported as a method fallback.

Set `type` to `json`, `text`, `base64`, `template`, `file-template`, `proxy`, `mountebank`, or `identity`. `response_body` is a string. For `base64`, provide standard Base64 data; the decoded bytes are sent as `application/octet-stream`. `response_headers` and `query_params` are JSON-encoded strings. `response_sequence` is a JSON array of response objects, for example:

```json
[
  {"response_status":200,"response_body":"{\"step\":1}"},
  {"response_status":503,"response_body":"{\"step\":2}"}
]
```

The sequence cycles in order. Each variant can override `response_status`, `response_headers`, `response_body`, `type`, and `response_delay_ms`.

## REST management endpoints

All management routes below are under `/api/v1` and require a bearer token, except login and token validation.

| Method | Route | Purpose |
| --- | --- | --- |
| `POST` | `/login` | Issue a token |
| `GET` | `/validate-token` | Validate the bearer token |
| `GET`, `POST` | `/projects` | List or create projects |
| `GET`, `POST` | `/users` | Admin only: list or create users |
| `PUT`, `DELETE` | `/projects/{project_id}/users/{user_id}` | Admin only: grant or revoke project access |
| `PUT`, `DELETE` | `/projects/{project_id}` | Rename or delete a project as a workspace admin |
| `GET`, `POST` | `/projects/{project_id}/stub` | List or create REST stubs |
| `GET`, `PUT`, `DELETE` | `/projects/{project_id}/stub/{id}` | Read, update, or delete a stub |
| `GET` | `/projects/{project_id}/stub-requests?limit=100` | Read recent matched and unmatched requests (limit 1–500) |
| `GET`, `POST` | `/projects/{project_id}/openapi` | Export or import OpenAPI 3 JSON/YAML |

The OpenAPI importer creates one stub per supported HTTP operation and imports the lowest numeric response code and its example. Imports are validated and committed in one database transaction. Within a project, an exact path, method, and query-condition combination can be registered only once.

The first configured `AUTH_USER` is created as an admin with a bcrypt password hash. Bootstrap credentials are not reapplied after the account exists. Admins can create users with `POST /api/v1/users` using `{"username":"alice","password":"at-least-12-chars","role":"user"}`. The default role is `user`. Grant project membership with `PUT /api/v1/projects/{project_id}/users/{user_id}`. The project update and deletion routes above require workspace admin access.

## gRPC mocks

Upload a `.proto` file using the authenticated management API:

```sh
curl -sS http://localhost:8080/api/v1/projects/1/grpc/upload-proto \
  -H 'Authorization: Bearer <token>' \
  -F 'proto=@./greeter.proto'
```

Create a response stub for a method in that proto. Use the fully qualified method path `<package>.<Service>.<Method>` and a JSON response matching the protobuf output message:

```sh
curl -sS http://localhost:8080/api/v1/projects/1/grpc/stub \
  -H 'Authorization: Bearer <token>' \
  -H 'Content-Type: application/json' \
  -d '{"name":"Say hello","path":"example.Greeter.SayHello","response_body":"{\"message\":\"Hello\"}"}'
```

The gRPC server currently handles unary calls on port `50051`. If the same protobuf package is registered in several projects, send gRPC metadata `x-project-id` to select the project.

## Local development

For the Go API, configure `config/config_local.yaml` and set the required `AUTH_USER`, `AUTH_PASSWORD`, and `AUTH_JWT_SECRET` environment variables, then run:

```sh
go run . --config=./config/config_local.yaml
```

See the [UI feature map](docs/frontend-coverage.md) for workspace navigation and the management API explorer.

For the UI, install dependencies in `client2/my-app` with `npm install`, then run `npm run dev`. Production assets can be built with `npm run build` (client and SSR bundles).

## Checks

```sh
go test ./...
```

```sh
cd client2/my-app
npx tsc --noEmit
npm run build
```
