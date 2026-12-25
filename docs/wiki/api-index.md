[Вики SuperMock](README.md) · [Карта интерфейса](../frontend-coverage.md)

# От API к интерфейсу

Найдите путь через Ctrl+F. Добавьте перед ним `/api/v1`. Вместо параметров в фигурных скобках подставьте идентификаторы своих ресурсов. В последнем столбце указана точка входа в интерфейсе и ссылка на руководство.

Одна задача может соответствовать нескольким методам. Например, изменение одного лимита в форме сохраняет набор правил целиком, а API также позволяет обновить отдельное правило по имени. Совместимые пути `/mock-apis` и `/projects` перечислены отдельно. Ссылка показывает, где решить задачу, и не гарантирует, что браузер отправит запрос по данному адресу.

В каталоге учтены маршруты управления из `GET /api/v1/operations`. Сам каталог, `OPTIONS`, вход, публичные песочницы, портал и вызовы моков в него не входят. Для просмотра точного ответа конкретного метода используйте **API explorer**. Сервер проверяет права при выполнении операции.

## CLI, Runner, AI и MCP

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| POST | `/mock-apis/{project_id}/assistant` | [AI assistant](automation.md) |
| POST | `/projects/{project_id}/assistant` | [AI assistant](automation.md) |

## От рабочей области до ответа

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| POST | `/mock-apis` | [Projects → Create project](concepts.md) |
| DELETE, GET, PUT | `/mock-apis/{project_id}` | [Projects → Edit project](concepts.md) |
| PUT | `/mock-apis/{project_id}/host` | [Edit project](concepts.md) |
| GET | `/mock-hosts/{host_id}` | [Projects → My access](concepts.md) |
| GET | `/organisations/{organisation_id}/mock-hosts` | [Projects → My access](concepts.md) |
| GET, POST | `/projects` | [Projects → Create project](concepts.md) |
| DELETE, GET, PUT | `/projects/{project_id}` | [Projects → Edit project](concepts.md) |

## Источники данных

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET | `/data-sources` | [Projects → Data source access](data.md) |
| DELETE, GET, PUT | `/data-sources/{source_id}` | [Projects → Data source access](data.md) |
| GET | `/data-sources/{source_id}/data` | [Projects → Data source access](data.md) |
| GET | `/data-sources/{source_id}/metadata` | [Projects → Data source access](data.md) |
| GET | `/data-sources/{source_id}/roles` | [Projects → Data source access](data.md) |
| DELETE, PUT | `/data-sources/{source_id}/roles/team/{subject_id}` | [Projects → Data source access](data.md) |
| DELETE, PUT | `/data-sources/{source_id}/roles/user/{subject_id}` | [Projects → Data source access](data.md) |
| GET, POST | `/database-connections` | [Projects → Database connections](data.md) |
| POST | `/database-connections/test` | [Projects → Database connections](data.md) |
| DELETE, GET, PATCH, PUT | `/database-connections/{connection_id}` | [Projects → Database connections](data.md) |
| GET | `/projects/{project_id}/csv-sources` | [Endpoints → Tools → State & behavior](data.md) |
| DELETE, GET, POST, PUT | `/projects/{project_id}/csv-sources/{name}` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/csv-sources/{name}/shares` | [Endpoints → Tools → State & behavior](data.md) |
| DELETE, PUT | `/projects/{project_id}/csv-sources/{name}/shares/{recipient_id}` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/database-sources` | [Endpoints → Tools → State & behavior](data.md) |
| DELETE, POST, PUT | `/projects/{project_id}/database-sources/{name}` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/database-sources/{name}/preview` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/database-sources/{name}/shares` | [Endpoints → Tools → State & behavior](data.md) |
| DELETE, PUT | `/projects/{project_id}/database-sources/{name}/shares/{recipient_id}` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/shared-csv-sources` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/shared-database-sources` | [Endpoints → Tools → State & behavior](data.md) |
| GET | `/projects/{project_id}/shared-database-sources/{owner_id}/{name}/preview` | [Endpoints → Tools → State & behavior](data.md) |

## Импорт и перенос проектов

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| POST | `/mock-apis/{project_id}/imports` | [Endpoints → Tools → Import jobs](imports.md) |
| GET | `/mock-apis/{project_id}/jobs/{job_id}` | [Endpoints → Tools → Import jobs](imports.md) |
| POST | `/projects/from-wiremock` | [Projects → Import project](imports.md) |
| POST | `/projects/{project_id}/har` | [Endpoints → Tools → Import & export](imports.md) |
| POST | `/projects/{project_id}/mountebank` | [Endpoints → Tools → Import & export](imports.md) |
| POST | `/projects/{project_id}/postman` | [Endpoints → Tools → Import & export](imports.md) |
| GET, POST, PUT | `/projects/{project_id}/wiremock` | [Endpoints → Tools → Import & export](imports.md) |
| POST | `/projects/{project_id}/wiremock/recordings` | [Endpoints → Tools → Import jobs](imports.md) |

## Журнал HTTP и проверка вызовов

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| POST | `/mock-apis/{project_id}/request` | [Test request](journal.md) |
| DELETE, GET | `/mock-apis/{project_id}/requests` | [HTTP history](journal.md) |
| POST | `/mock-apis/{project_id}/requests/count` | [HTTP history](journal.md) |
| POST | `/mock-apis/{project_id}/requests/find` | [HTTP history](journal.md) |
| POST | `/mock-apis/{project_id}/requests/remove` | [HTTP history](journal.md) |
| POST | `/mock-apis/{project_id}/requests/remove-by-metadata` | [HTTP history](journal.md) |
| POST | `/mock-apis/{project_id}/requests/reset` | [HTTP history](journal.md) |
| GET | `/mock-apis/{project_id}/requests/unmatched` | [HTTP history](journal.md) |
| DELETE, GET | `/mock-apis/{project_id}/requests/{request_id}` | [HTTP history](journal.md) |
| GET, PUT | `/projects/{project_id}/journal-settings` | [Request log](journal.md) |
| DELETE, GET | `/projects/{project_id}/requests` | [HTTP history](journal.md) |
| POST | `/projects/{project_id}/requests/count` | [HTTP history](journal.md) |
| POST | `/projects/{project_id}/requests/find` | [HTTP history](journal.md) |
| POST | `/projects/{project_id}/requests/remove` | [HTTP history](journal.md) |
| POST | `/projects/{project_id}/requests/remove-by-metadata` | [HTTP history](journal.md) |
| POST | `/projects/{project_id}/requests/reset` | [HTTP history](journal.md) |
| GET | `/projects/{project_id}/requests/unmatched` | [HTTP history](journal.md) |
| DELETE, GET | `/projects/{project_id}/requests/{request_id}` | [HTTP history](journal.md) |
| DELETE, GET, POST | `/projects/{project_id}/stub-requests` | [Request log](journal.md) |
| POST | `/projects/{project_id}/stub-requests/remove` | [Request log](journal.md) |
| DELETE, GET | `/projects/{project_id}/stub-requests/{request_id}` | [Request log](journal.md) |
| POST | `/projects/{project_id}/stub-requests/{request_id}/convert` | [Request log](journal.md) |

## Правила WireMock

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| DELETE, GET, POST | `/mock-apis/{project_id}/mappings` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/mock-apis/{project_id}/mappings/find-by-metadata` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/mock-apis/{project_id}/mappings/import` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/mock-apis/{project_id}/mappings/remove` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/mock-apis/{project_id}/mappings/remove-by-metadata` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/mock-apis/{project_id}/mappings/reset` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/mock-apis/{project_id}/mappings/save` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| DELETE, GET, PUT | `/mock-apis/{project_id}/mappings/{mapping_id}` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| DELETE, GET, POST | `/projects/{project_id}/mappings` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/projects/{project_id}/mappings/find-by-metadata` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/projects/{project_id}/mappings/import` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/projects/{project_id}/mappings/remove` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/projects/{project_id}/mappings/remove-by-metadata` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/projects/{project_id}/mappings/reset` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| POST | `/projects/{project_id}/mappings/save` | [Endpoints → Tools → WireMock mappings](mappings.md) |
| DELETE, GET, PUT | `/projects/{project_id}/mappings/{mapping_id}` | [Endpoints → Tools → WireMock mappings](mappings.md) |

## Сопоставление запросов и ответы

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, POST | `/projects/{project_id}/stub` | [Endpoints → Stubs](matching.md) |
| DELETE, GET, PUT | `/projects/{project_id}/stub/{id}` | [Endpoints → Stubs](matching.md) |

## Контракт OpenAPI и публикация справки

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, POST | `/git-keys` | [Endpoints → OpenAPI → Git](openapi.md) |
| DELETE, PUT | `/git-keys/{key_id}` | [Endpoints → OpenAPI → Git](openapi.md) |
| GET | `/git-keys/{key_id}/roles` | [Endpoints → OpenAPI → Git](openapi.md) |
| DELETE, PUT | `/git-keys/{key_id}/roles/team/{subject_id}` | [Endpoints → OpenAPI → Git](openapi.md) |
| DELETE, PUT | `/git-keys/{key_id}/roles/user/{subject_id}` | [Endpoints → OpenAPI → Git](openapi.md) |
| GET, PUT | `/mock-apis/{project_id}/open-api` | [Endpoints → Tools → API contracts](openapi.md) |
| GET, PUT | `/mock-apis/{project_id}/settings/openapi` | [Endpoints → Tools → API contracts](openapi.md) |
| GET, POST | `/projects/{project_id}/openapi` | [Endpoints → Tools → API contracts](openapi.md) |
| DELETE, GET, PUT | `/projects/{project_id}/openapi-contract` | [Endpoints → Tools → API contracts](openapi.md) |
| DELETE, GET, POST, PUT | `/projects/{project_id}/openapi-git` | [Endpoints → Tools → API contracts](openapi.md) |

## История, версии и показатели

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, POST | `/organisations/self/audit-destinations` | [My profile → Audit events](operations.md) |
| DELETE | `/organisations/self/audit-destinations/{destination_id}` | [My profile → Audit events](operations.md) |
| POST | `/organisations/self/audit-destinations/{destination_id}/test` | [My profile → Audit events](operations.md) |
| GET | `/projects/{project_id}/audit-events` | [Overview → Access & history](operations.md) |
| GET | `/projects/{project_id}/versions` | [Overview → Access & history](operations.md) |
| GET | `/projects/{project_id}/versions/{version_id}` | [Overview → Access & history](operations.md) |
| POST | `/projects/{project_id}/versions/{version_id}/restore` | [Overview → Access & history](operations.md) |
| GET | `/subscriptions/{subscription_id}/usage` | [My profile → Workspace usage](operations.md) |

## Задержки, ограничения и сбои

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, PUT | `/mock-apis/{project_id}/settings/chaos` | [Endpoints → Tools → State & behavior](performance.md) |
| GET, PUT | `/mock-apis/{project_id}/settings/delayDistribution` | [Endpoints → Tools → State & behavior](performance.md) |
| GET, POST, PUT | `/mock-apis/{project_id}/settings/rateLimits` | [Endpoints → Tools → State & behavior](performance.md) |
| DELETE, GET, PUT | `/mock-apis/{project_id}/settings/rateLimits/{name}` | [Endpoints → Tools → State & behavior](performance.md) |
| GET, PUT | `/projects/{project_id}/chaos` | [Endpoints → Tools → State & behavior](performance.md) |
| GET, PUT | `/projects/{project_id}/delay-distribution` | [Endpoints → Tools → State & behavior](performance.md) |
| DELETE, GET, POST, PUT | `/projects/{project_id}/rate-limits` | [Endpoints → Tools → State & behavior](performance.md) |
| DELETE, GET, PUT | `/projects/{project_id}/rate-limits/{name}` | [Endpoints → Tools → State & behavior](performance.md) |

## GraphQL и gRPC

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| DELETE, GET, PUT | `/projects/{project_id}/graphql-schema` | [Overview → GraphQL](protocols.md) |
| GET, PUT | `/projects/{project_id}/grpc/descriptor-set` | [Overview → gRPC](protocols.md) |
| GET | `/projects/{project_id}/grpc/methods` | [Overview → gRPC](protocols.md) |
| GET | `/projects/{project_id}/grpc/methods/{method}/descriptor` | [Overview → gRPC](protocols.md) |
| GET | `/projects/{project_id}/grpc/methods/{method}/examples` | [Overview → gRPC](protocols.md) |
| POST | `/projects/{project_id}/grpc/request` | [Overview → gRPC](protocols.md) |
| GET, POST | `/projects/{project_id}/grpc/stub` | [Overview → gRPC](protocols.md) |
| DELETE, GET, PUT | `/projects/{project_id}/grpc/stub/{id}` | [Overview → gRPC](protocols.md) |
| POST | `/projects/{project_id}/grpc/upload-proto` | [Overview → gRPC](protocols.md) |

## Запись трафика, прокси и файлы

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, HEAD | `/mock-apis/{project_id}/files/{filename}` | [Record traffic](recording.md) |
| POST | `/mock-apis/{project_id}/recordings/snapshot` | [Record traffic](recording.md) |
| POST | `/mock-apis/{project_id}/recordings/start` | [Record traffic](recording.md) |
| GET | `/mock-apis/{project_id}/recordings/status` | [Record traffic](recording.md) |
| POST | `/mock-apis/{project_id}/recordings/stop` | [Record traffic](recording.md) |
| GET, HEAD | `/projects/{project_id}/files/{filename}` | [Record traffic](recording.md) |
| DELETE, GET, POST | `/projects/{project_id}/recording` | [Record traffic](recording.md) |

## Защита моков, подпись и тестовые JWT

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, PUT | `/mock-apis/{project_id}/settings/certificate` | [Overview → Signing & JWT](security.md) |
| GET | `/projects/{project_id}/jwt-settings` | [Overview → Signing & JWT](security.md) |
| DELETE, GET, PUT | `/projects/{project_id}/settings/certificate` | [Overview → Signing & JWT](security.md) |
| DELETE, GET, PUT | `/projects/{project_id}/settings/mock-auth` | [Overview → Project access → HTTP mock authentication](security.md) |

## Состояние и сценарии

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET | `/mock-apis/{project_id}/scenarios` | [State & scenarios](state.md) |
| POST | `/mock-apis/{project_id}/scenarios/reset` | [State & scenarios](state.md) |
| GET, PUT | `/mock-apis/{project_id}/settings/state` | [State & scenarios](state.md) |
| GET, PUT | `/projects/{project_id}/scenarios` | [State & scenarios](state.md) |
| POST | `/projects/{project_id}/scenarios/reset` | [State & scenarios](state.md) |

## Окружения и каталог шаблонов

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET | `/api-templates` | [Projects → Start from a template](templates.md) |
| POST | `/api-templates/sync` | [Template library](templates.md) |
| GET | `/api-templates/{slug}` | [Template library](templates.md) |
| GET | `/api-templates/{slug}/preview` | [Projects → Start from a template](templates.md) |
| POST | `/api-templates/{slug}/projects` | [Projects → Start from a template](templates.md) |
| POST | `/environments` | [Projects → New environment](templates.md) |

## Участники и доступ

| Методы | Путь | Экран и руководство |
| --- | --- | --- |
| GET, PUT | `/organisations/{organisation_id}` | [My profile → Organisation](workspace.md) |
| DELETE | `/organisations/{organisation_id}/members/{user_id}` | [My profile → Organisation](workspace.md) |
| PUT | `/organisations/{organisation_id}/members/{user_id}/role` | [My profile → Organisation](workspace.md) |
| GET | `/organisations/{organisation_id}/teams` | [My profile → Organisation](workspace.md) |
| GET | `/organisations/{organisation_id}/users` | [My profile → Organisation](workspace.md) |
| GET | `/projects/{project_id}/roles` | [Overview → Project access](workspace.md) |
| DELETE, PUT | `/projects/{project_id}/roles/team/{subject_id}` | [Overview → Project access](workspace.md) |
| DELETE, PUT | `/projects/{project_id}/roles/user/{subject_id}` | [Overview → Project access](workspace.md) |
| DELETE, PUT | `/projects/{project_id}/roles/workspace` | [Overview → Project access](workspace.md) |
| DELETE, PUT | `/projects/{project_id}/users/{user_id}` | [Overview → Project access](workspace.md) |
| GET, POST | `/teams` | [Projects → Teams](workspace.md) |
| DELETE, GET, PUT | `/teams/{team_id}` | [Projects → Teams](workspace.md) |
| GET, POST | `/teams/{team_id}/members` | [Projects → Teams](workspace.md) |
| DELETE, PUT | `/teams/{team_id}/members/{user_id}` | [Projects → Teams](workspace.md) |
| GET, POST | `/users` | [Projects → Users / My profile](workspace.md) |
| DELETE, GET, PUT | `/users/{user_id}` | [Projects → Users / My profile](workspace.md) |
| DELETE, GET | `/users/{user_id}/api-token` | [My profile](workspace.md) |
| GET | `/users/{user_id}/apis` | [Projects → My access / Users → Access](workspace.md) |
| GET | `/users/{user_id}/data-sources` | [Projects → My access / Users → Access](workspace.md) |
| DELETE, GET, PUT | `/users/{user_id}/oidc` | [My profile](workspace.md) |
| POST | `/users/{user_id}/regenerate-api-token` | [My profile](workspace.md) |
| GET | `/users/{user_id}/teams` | [Projects → My access / Users → Access](workspace.md) |
