# Управление состоянием и настройками WireMock Cloud

Пути ниже указываются относительно `/api/v1/mock-apis/{project_id}`. Используется авторизация SuperMock. Читатель проекта может просматривать данные. Для изменений нужно право записи. Исключение составляют настройки сертификатов, доступные только администраторам.

## Сценарии

[GET /scenarios](https://docs.wiremock.io/api-reference/state/get-all-scenarios) возвращает объект с массивом `scenarios`. В полном представлении есть имя, текущее состояние, допустимые состояния с `Started` и привязанные правила `mappings`. UUID сценария вычисляется из идентификатора проекта и имени сценария, поэтому остаётся прежним при переходах между состояниями.

`GET /scenarios?detail=summary` возвращает только `name` и `state` без загрузки тел ответов. Другие значения `detail` дают полное представление. У исходного `/api/v1/projects/{project_id}/scenarios` сохранён прежний формат массива.

[POST /scenarios/reset](https://docs.wiremock.io/api-reference/state/reset-all-state) без тела и параметров возвращает все сценарии проекта в `Started` и удаляет динамические значения в одной транзакции. Ответ при успехе имеет код 200. Журнал запросов и настройки контекстов сохраняются. Существующий маршрут `/projects/{project_id}/scenarios/reset` без `scope=project` затрагивает только сценарии.

## Контекст по умолчанию

`GET` и [PUT /settings/state](https://docs.wiremock.io/api-reference/settings/update-state-settings) читают и сохраняют выражение для [динамического состояния](wiremock-state.md). Например, `{"state":{"defaultContextExpression":"{{request.headers.X-Session-Id}}"}}` разделяет значения по заголовку сессии. Пустая строка возвращает общий контекст проекта. Настройка доступна и через `/projects/{project_id}/scenarios?view=settings`.

## Задержка ответов

`GET` и [PUT /settings/delayDistribution](https://docs.wiremock.io/api-reference/settings/update-delay-distribution) используют общую настройку с `/projects/{project_id}/delay-distribution`. Например, `{"delayDistribution":{"type":"uniform","lower":2,"upper":7}}` задаёт случайную задержку от 2 до 7 мс. Доступны также `fixed`, `lognormal` и `none`. Максимальная задержка распределения составляет 60 секунд. Явное распределение в правиле имеет приоритет.

## Имитация сбоев

`GET` и [PUT /settings/chaos](https://docs.wiremock.io/api-reference/settings/update-chaos-settings) управляют настройкой `/projects/{project_id}/chaos`. Например, `{"chaos":{"enabled":true,"percentageFailures":5,"httpErrors":[{"status":503}]}}` возвращает HTTP 503 в среднем для 5 % запросов. Остальные режимы включаются через `enabled` внутри `socketClose`, `socketReset`, `invalidHttp` и `longDelay`. Для включённого `longDelay` задайте `durationMillis` от 1 до 60000.

PUT заменяет настройку целиком. Непустой `httpErrors` включает режим HTTP-ошибок. Если он отключён в SuperMock, GET возвращает пустой массив. При повторной записи через Cloud ранее сохранённые неактивные коды удаляются.

## Ограничение частоты запросов

`GET` и [PUT /settings/rateLimits](https://docs.wiremock.io/api-reference/settings/replace-all-rate-limits) читают и заменяют все лимиты проекта. Например, `{"rateLimits":{"main":{"rate":1,"unit":"minutes"}}}` разрешает один запрос в минуту для правил с трансформером `rate-limit` и параметром `rateLimitName`, равным `main`. Следующий запрос получает HTTP 429. Повторное сохранение тех же параметров не восполняет запас запросов.

Настройки общие с `/projects/{project_id}/rate-limits`. При удалении лимита привязка к нему снимается со всех правил. Пустой объект `{"rateLimits":{}}` удаляет все лимиты проекта.

[POST /settings/rateLimits](https://docs.wiremock.io/api-reference/settings/create-a-rate-limit) создаёт отдельный лимит, например `{"rateLimit":{"id":"main","rate":10,"unit":"seconds","burst":5}}`. Ответ 201 содержит одинаковые адреса в `Location` и `links.self`. По этому адресу доступны GET, PUT и DELETE. Повторное создание имени возвращает 409. Для имён с `/` и имён `.` и `..` используйте ссылку из ответа. Она указывает на маршрут SuperMock с параметром `id`, чтобы имя не меняло путь.

## Валидация OpenAPI

С миграции 109 режим `none` в `/projects/{project_id}/openapi-contract?mode=none` отключает проверку запросов и ответов, сохраняя документ. В редакторе выберите **Keep document without validation** и сохраните изменения. Настройки генерации и публикации остаются доступны. Кнопка **Delete saved contract** удаляет документ. При откате миграции режим `none` заменяется на `soft`.

### Настройки контракта через Cloud

`GET` и [PUT /settings/openapi](https://docs.wiremock.io/api-reference/settings/update-openapi-settings) читают и заменяют параметры сохранённого контракта. Ответ не содержит сам документ. При отсутствии контракта GET показывает выключенные настройки, а PUT возвращает 409. Изменение версии во время записи также возвращает 409.

Пример запроса с проверкой по спецификации и закрытой документацией

```json
{"openapi":{"validationMode":"hard_spec_compliant","portalEnabled":false,"portalSecurity":{"type":"NONE"},"generateOpenApiFromStubs":false,"generateStubsFromOpenApi":false,"generateDefaultStubs":false}}
```

Поддерживаются `none`, `soft`, `hard` и `hard_spec_compliant` (в SuperMock это `hard-spec`). Пропущенный режим означает `none`, пропущенные переключатели выключены. Область проверки ответов сохраняется. При `portalEnabled: false` портал закрыт. Доступ к включённому порталу задаёт `portalSecurity.type`. При отсутствии поля сохраняется прежний режим.

### Доступ к порталу

После миграции 110 параметр `{"openapi":{"portalEnabled":true,"portalSecurity":{"type":"OIDC"},"validationMode":"soft"}}` открывает документацию только для пользователей общей рабочей области, вошедших через SSO и имеющих право чтения проекта. Для GET и HEAD по адресу `/api/v1/public/openapi/{project_id}` передайте `Authorization: Bearer` с токеном сессии SuperMock, полученным через SSO. Пароль и персональный API-токен для просмотра не подходят. Доступ прекращается при отзыве прав или удалении привязки OIDC. Без настроенного SSO защищённая страница остаётся закрытой.

В редакторе OpenAPI включите **Enable API documentation**, выберите **Documentation access → Project readers signed in with SSO** и сохраните контракт. Ссылка **Open SSO documentation** ведёт на `/portal/{project_id}` в веб-клиенте. После входа читатель возвращается на ту же страницу. Токен сессии передаётся только в заголовке запроса.

Режим `NONE` разрешает чтение всем, у кого есть ссылка. В собственном API SuperMock укажите `portalSecurity=OIDC` или `portalSecurity=NONE` при сохранении контракта. Восстановление версии всегда выключает публикацию. Откат миграции 110 снимает защищённые страницы с публикации.

## Сертификаты для шаблонов

`GET` и [PUT /settings/certificate](https://docs.wiremock.io/api-reference/settings/set-mock-api-certificate-settings) доступны только администратору. Для записи укажите все четыре поля объекта `certificate` — `rsa256PublicKey`, `rsa256PrivateKey`, `x509Certificate` и `hmacSecret`. Сервер проверяет пару ключей и сертификат и использует настроенный `SUPERMOCK_DB_CONNECTION_KEY` для шифрования.

В отличие от формата ответа Cloud, SuperMock возвращает только открытый ключ, сертификат и признак `hasHmacSecret`. Для удаления и частичных наборов ключей доступен исходный маршрут `/projects/{project_id}/settings/certificate`.

## Исходный документ OpenAPI

[GET](https://docs.wiremock.io/api-reference/openapi/get-openapi-document-for-mock-api) и [PUT /open-api](https://docs.wiremock.io/api-reference/openapi/update-openapi-document-for-mock-api) используют объект `{"openApi":{"doc":"..."}}`. В поле `doc` передайте исходный YAML или JSON OpenAPI 3.0 размером до 2 МиБ. Чтение отсутствующего контракта возвращает пустую строку. Сохранение возвращает 204.

Первое сохранение через этот маршрут включает мягкую проверку и генерацию заглушек. При замене сохраняются действующие параметры генерации, проверки и доступа к порталу. Документ и его заглушки обновляются одной транзакцией. Если во время записи контракт изменился, сервер возвращает 409.

[Правила обновления WireMock Cloud](https://docs.wiremock.io/openAPI/openapi) сохраняют ранее созданные заглушки при удалении пути из документа. SuperMock следует этому правилу. Чтобы убрать маршрут из работающего мока, удалите его заглушку отдельно.
