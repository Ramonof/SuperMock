# Каталог шаблонов API

Каталог хранит независимые определения REST и Unstructured в рабочей области. Для установки примените миграцию `104_api_templates` штатным мигратором. Она создаёт пустой каталог в основной схеме и в каждой существующей личной схеме. В новой личной области каталог создаётся при инициализации.

Все маршруты используют авторизацию SuperMock. Участники могут просматривать шаблоны своей организации. Публиковать, обновлять и удалять шаблоны может администратор организации. В личной области это право есть у её владельца. Доступ к каталогу не зависит от прав на отдельный проект. Не включайте в шаблоны реальные токены, cookies и другие секреты.

## Встроенные шаблоны

`GET /api/v1/api-templates?includeBuiltins=true` добавляет к шаблонам рабочей области встроенные примеры из [подборки WireMock Cloud](https://changes.wiremock.io/publications/new-api-templates-available). Без этого параметра список содержит только пользовательские шаблоны. Для встроенных записей доступны те же запросы просмотра и создания проекта. Их идентификаторы начинаются с `builtin.`. Синхронизация управляет только записями рабочей области, включая расчёт `revision` и удаление через `prune`.

Проект получает копию контракта OpenAPI и локальные заглушки. Встроенные определения с разделом `x-supermock-mappings` могут связывать запросы через динамическое состояние проекта. Этот раздел обрабатывается только при сборке встроенного каталога. Обычный импорт OpenAPI не запускает его правила. Эти примеры составлены для SuperMock по документации поставщиков. Они не отправляют запросы во внешние API, не проверяют ключи. У шаблонов без правил состояния ответы фиксированы. Значения параметров пути могут отличаться от идентификаторов в примерах ответов.

| Сервис | Идентификатор | Примеры |
| --- | --- | --- |
| [SAML IDP](identity-templates.md#saml-idp) | `builtin.saml-idp` | Форма тестового входа, метаданные, сертификат и дважды подписанный SAML-ответ с дополнительными атрибутами |
| [Google Sign-In Mock](identity-templates.md#google-sign-in-mock) | `builtin.google-sign-in` | Вход по коду, PKCE, подтверждение устройства, подписанный ID-токен, JWKS, профиль, обновление и отзыв токенов |
| [OpenAI](https://developers.openai.com/api/docs/guides/streaming-responses) | `builtin.openai` | Responses, Chat Completions с SSE, список моделей и один тестовый вектор размерности 3. Для ошибки 429 передайте `X-SuperMock-Status: 429` |
| [Anthropic Claude](https://platform.claude.com/docs/en/build-with-claude/streaming) | `builtin.anthropic` | Messages, SSE, фиксированное число токенов, модели. Для перегрузки передайте `X-SuperMock-Status: 529` |
| [Google Gemini](https://ai.google.dev/api/generate-content) | `builtin.gemini` | Модели и генерация контента v1beta. Поток возвращает массив JSON или SSE при `alt=sse`. Подсчёт токенов и вектор фиксированы. Ошибка квоты через `X-SuperMock-Status: 429` |
| [GitHub](https://docs.github.com/en/rest/issues/issues) | `builtin.github` | Пользователь, репозиторий, создание, чтение, изменение и закрытие задач. Список показывает все состояния. Нумерация ведётся отдельно по репозиториям |
| [Okta](https://developer.okta.com/docs/api/openapi/okta-management/management/tag/User/) | `builtin.okta` | Создание и поиск по ID, изменение полей имени и почты, группа Everyone, приостановка и восстановление доступа. Первый DELETE деактивирует пользователя, второй удаляет. Для тестов используйте только вымышленные данные |
| [Stripe](https://www.wiremock.io/sandboxes/stripe) | `builtin.stripe` | Клиенты, тестовые платежи и связанные с ними записи Charge |
| [Jira Cloud Platform](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issues/) | `builtin.jira-cloud` | Профиль пользователя, создание и чтение задачи |
| [Resend](https://resend.com/docs/api-reference/emails/send-email) | `builtin.resend` | Отправка, статус доставки и список писем |
| [ElevenLabs](https://elevenlabs.io/docs/api-reference/voices/search) | `builtin.elevenlabs` | Голоса, карточка голоса и модели синтеза речи |
| [Tavily](https://docs.tavily.com/documentation/api-reference/endpoint/search) | `builtin.tavily` | Поиск, извлечение текста и карта сайта |
| [Perplexity](https://docs.perplexity.ai/api-reference/sonar-post) | `builtin.perplexity` | Ответ Sonar с источниками и результаты поиска |
| [Discord](https://docs.discord.com/developers/resources/message) | `builtin.discord` | Аккаунт бота, история канала, чтение и отправка сообщения |
| [Snowflake](https://docs.snowflake.com/en/developer-guide/sql-api/reference) | `builtin.snowflake` | Отправка, результат и отмена запроса без выполнения SQL |
| [Hugging Face](https://huggingface.co/docs/hub/api) | `builtin.hugging-face` | Поиск моделей и наборов данных, чтение карточек репозиториев |
| [WhatsApp Business Messaging](https://www.postman.com/meta/whatsapp-business-platform/collection/wlk6lh4/whatsapp-cloud-api) | `builtin.whatsapp-business` | Номера компании, профиль и подтверждение приёма сообщения |

## Выбор шаблона в интерфейсе

На странице проектов введите имя и нажмите `Start from a template`. Найдите шаблон по имени, идентификатору, описанию или тегу. В списке `Workspace` собраны шаблоны рабочей области, а в `Built-in examples` доступны встроенные примеры. Проверьте тип, описание и примеры маршрутов, затем нажмите кнопку `+`. Интерфейс создаёт проект именно из просмотренной версии. Если шаблон изменился, имя проекта сохранится и нужно будет повторно выбрать шаблон.

Для возврата к пустому проекту нажмите `Start with a blank project`. Для собственного поддомена включите `Use a custom subdomain` и введите одну DNS-метку. В API для этого укажите поле `hostname` рядом с `digest`. Поддомен резервируется одновременно с созданием проекта. Если имя занято, сервер отвечает HTTP 409 и откатывает создание проекта.

## HTTP API

- `GET /api/v1/api-templates` возвращает версию каталога `revision` и список `templates` с описанием, тегами, контрольной суммой, количеством заглушек и признаком наличия логотипа.
- `GET /api/v1/api-templates/{slug}` возвращает полное определение шаблона. Логотип хранится как данные Base64 в JSON.
- `POST /api/v1/api-templates/sync` проверяет весь набор до записи. Сначала отправьте запрос с `dryRun: true`. Для публикации повторите его с `dryRun: false` и полученным значением `revision`. Без версии сервер отвечает HTTP 428. Если каталог изменился, сервер отвечает HTTP 412 и нужно повторить предварительный просмотр.

```json
{
  "dryRun": true,
  "prune": false,
  "templates": [
    {
      "slug": "invoices",
      "name": "Invoices",
      "type": "Unstructured",
      "tags": ["demo"],
      "mappings": [
        {"request":{"method":"GET","urlPath":"/invoices"},"response":{"status":200,"jsonBody":[]}}
      ]
    }
  ]
}
```

В плане `actions` перечислены действия `create`, `update`, `unchanged`, `keep` и `delete`. Прямой запрос API удаляет отсутствующие шаблоны только с `prune: true`. Поле `revision` в ответе обозначает исходную версию плана. Для следующей синхронизации запросите новую версию.

Лимиты составляют 500 шаблонов в каталоге, 64 МиБ на запрос, 20 МиБ на заглушки одного шаблона, 2 МиБ на контракт OpenAPI 3.0 и 1 МиБ на логотип. Идентификатор `slug` начинается с латинской буквы или цифры и допускает также `-` и `_`, длина до 128 символов. Заглушки с привязками к лимитам частоты или источникам данных конкретного проекта отклоняются.

## Создание проекта

`POST /api/v1/api-templates/invoices/projects?name=My%20invoices` создаёт независимый проект в текущей рабочей области. Участник получает права администратора созданного проекта. Проект, заглушки и контракт REST сохраняются в одной транзакции. Изменение или удаление шаблона не меняет уже созданные проекты.

При выборе конкретной версии передайте в `If-Match` значение `ETag`, полученное при чтении шаблона. Сервер ответит HTTP 412, если шаблон уже изменился. Успешный ответ HTTP 201 содержит `id`, `name` и число скопированных заглушек `imported`.

## Поиск из CLI

Локальная команда SuperMock `go run ./cmd/record templates list --query jira` ищет среди встроенных шаблонов и шаблонов рабочей области. Как и для `templates sync`, укажите `SUPERMOCK_TOKEN` и при необходимости `--api`. Параметры `--page` и `--limit` по умолчанию равны 1 и 20. В режиме `-o json` доступны поля `templates`, `total`, `page` и `limit`. Каждая запись содержит `slug` и `digest` выбранной версии.

## Создание из CLI

Передайте идентификатор и версию из вывода `templates list`. В PowerShell можно сохранить найденную запись, осмотреть её и использовать для создания проекта.

```powershell
$catalog = go run ./cmd/record templates list --query builtin.jira-cloud -o json | ConvertFrom-Json
$selected = $catalog.templates | Where-Object slug -eq 'builtin.jira-cloud'
$selected
go run ./cmd/record templates create "Support demo" --slug $selected.slug --digest $selected.digest
```

Можно добавить `--hostname support` для поддомена и `-o json` для получения `id`, `name` и `imported`. При HTTP 412 запросите список заново и проверьте изменения перед повторным запуском.

## Синхронизация из CLI

[Команда WireMock Cloud](https://docs.wiremock.io/cli/templates) соответствует `go run ./cmd/record templates sync`. Для SuperMock задайте `SUPERMOCK_TOKEN`. Сервер по умолчанию — `http://127.0.0.1:8080`. Для другого сервера укажите `--api https://...`. Адрес из манифеста не используется для публикации каталога.

```sh
go run ./cmd/record templates sync --dry-run
go run ./cmd/record templates sync --wiremock-dir service-a/.wiremock --wiremock-dir service-b/.wiremock --no-prune
```

По умолчанию используется `.wiremock/wiremock.yaml`. Каждый сервис создаёт один шаблон. В этом примере рядом с манифестом находятся каталог `api/invoices` с обязательным `openapi.yaml` и каталог `ping` с заглушками без контракта.

```yaml
services:
  invoices:
    type: REST
    path: api/invoices
    slug: invoices-api
    name: Invoices API
    description: Пример работы со счетами
    tags: [billing, demo]
  ping:
    type: Unstructured
    name: Ping
```

Если `path`, `slug` или `name` не заданы, для каждого из них используется ключ сервиса. Тип по умолчанию — REST. CLI читает необязательный `stub-mappings.yaml` с массивом `mappings` и один файл логотипа `logo.png`, `logo.svg`, `logo.jpg`, `logo.jpeg`, `logo.gif` или `logo.webp`. При отсутствии файла заглушек шаблон публикуется с пустым набором.

Для статического `response.bodyFileName` CLI читает файл из `__files/` в каталоге сервиса. В предпросмотр и публикацию попадает одна и та же копия содержимого в `body` или `base64Body`. Если файл отсутствует, путь небезопасен или итоговый набор превышает 20 МиБ, CLI останавливается до первого запроса к каталогу. Повторяющийся идентификатор, ссылка на каталог за пределами проекта или сервис GraphQL либо gRPC прерывают синхронизацию.

`--dry-run` отправляет набор на проверку и выводит план без записи. По умолчанию `--prune` предлагает удалить шаблоны, которых нет ни в одном из переданных каталогов. CLI перечисляет их идентификаторы и ждёт `y` или `yes`. Отказ и конец ввода отменяют всю операцию. Для публикации части каталога без удаления остальных используйте `--no-prune`. Флаги `--force` и `-f` обходят подтверждение только в режиме `--prune`. После конфликта версии повторите предварительный просмотр.

Задать один исходный каталог и режим предварительного просмотра можно через `templates.sync.wiremock_dir` и `templates.sync.dry_run` в файле значений или через `WMC_TEMPLATES_SYNC_WIREMOCK_DIR` и `WMC_TEMPLATES_SYNC_DRY_RUN`.

Для просмотра перед созданием используйте `GET /api/v1/api-templates/{slug}/preview`. Ответ содержит метаданные, логотип, общее количество заглушек и до восьми маршрутов без тел ответов. Вместо заголовка `If-Match` браузер может передать `{"digest":"…"}` с контрольной суммой из предварительного просмотра в теле запроса создания проекта.

## Клиенты Stripe

Создайте проект из `builtin.stripe` и подставьте его адрес вместо `BASE`. Все операции выполняются локально. Используйте вымышленные данные, поскольку тело запроса может попасть в журнал.

1. Отправьте `POST BASE/v1/customers` с типом `application/x-www-form-urlencoded` и телом `name=Alex&metadata[order]=A1`. Сохраните поле `id` из ответа.
2. Отправьте `POST BASE/v1/customers/{id}` с телом `metadata[status]=ready`. При чтении через `GET` вернутся оба поля метаданных. Поддерживаются также `email`, `name`, `phone` и `description`.
3. Запрос `GET BASE/v1/customers` возвращает активных клиентов от новых к старым. Постраничный вывод не применяется.
4. После `DELETE BASE/v1/customers/{id}` клиент исчезнет из списка. По его адресу останется признак `deleted`. Неизвестный идентификатор возвращает HTTP 404 с кодом `resource_missing`.

Данные хранятся в динамическом состоянии текущего проекта. Шаблон воспроизводит отдельные сценарии [Stripe в WireMock Cloud](https://www.wiremock.io/sandboxes/stripe). Проверка ключей и полный набор параметров Stripe в него не входят.

## Платежи Stripe

В [сценарии Stripe](https://www.wiremock.io/sandboxes/stripe) используются только фиктивные методы оплаты. Для всех запросов POST задайте `Content-Type: application/x-www-form-urlencoded`. Реальные платёжные реквизиты не нужны.

1. Вызовите `POST /v1/payment_intents` с телом `amount=1099&currency=usd`. Сумма задаётся в минимальных единицах валюты.
2. Возьмите `id` из ответа и передайте `payment_method=pm_card_visa` в `POST /v1/payment_intents/{id}/confirm`. Можно подтвердить платёж сразу, добавив `&payment_method=pm_card_visa&confirm=true` при создании.
3. Запросите `GET /v1/charges/{latest_charge}`. Поле `payment_intent` содержит ID исходного платежа. Повторное подтверждение завершённого платежа отклоняется с HTTP 400. Текущий статус доступен через `GET /v1/payment_intents/{id}`.

### Ручное списание

При создании передайте `capture_method=manual` и подтвердите платёж. Статус `requires_capture` означает, что сумму ещё можно списать. Вызовите `POST /v1/payment_intents/{id}/capture` без параметров для полного списания или передайте `amount_to_capture=600` для частичного. Остаток освобождается. Тестовый платёж и связанная запись Charge обновляются в одной транзакции. При превышении суммы или повторном вызове сервер возвращает HTTP 400.

### Отмена платежа

`POST /v1/payment_intents/{id}/cancel` переводит незавершённый платёж в `canceled`. Можно передать `cancellation_reason=duplicate`. При ручном списании до вызова `capture` резерв освобождается, а связанная запись Charge отражает возврат. Повторная отмена, подтверждение и списание после отмены возвращают HTTP 400. Завершённые платежи отменять нельзя.

### Отказ тестовой карты

Передайте `confirm=true&payment_method=pm_card_chargeDeclinedInsufficientFunds` при создании или укажите этот метод при подтверждении. В ответе HTTP 402 поле `error.decline_code` содержит `insufficient_funds`. Поддерживаются также `pm_card_chargeDeclined`, `pm_card_chargeDeclinedLostCard` и `pm_card_chargeDeclinedStolenCard`. Повторите подтверждение по `error.payment_intent.id` с `pm_card_visa`. Статус сменится на `succeeded`, а `last_payment_error` очистится.

### Ожидание 3D Secure

Метод `pm_card_threeDSecure2Required` при подтверждении переводит платёж в `requires_action`. В `next_action.type` возвращается `use_stripe_sdk`, списание не выполняется. Как в [описании сценария WireMock](https://www.wiremock.io/sandboxes/stripe), пример останавливается на запросе дополнительной аутентификации. Он не открывает банковскую страницу и не реализует взаимодействие с SDK. Платёж можно отменить.

### Возвраты Stripe

Передайте в `POST /v1/refunds` одно из полей `charge` или `payment_intent` в формате `application/x-www-form-urlencoded`. Например, для списания на 1550 единиц запрос `charge=ch_…&amount=550&reason=duplicate` вернёт 550. Следующий запрос `payment_intent=pi_…` без суммы вернёт оставшиеся 1000. В записи Charge поле `amount_refunded` накапливает сумму, а `refunded` становится истинным после полного возврата.

`GET /v1/refunds/{id}` возвращает отдельную запись. В `GET /v1/refunds` новые записи идут первыми. Возврат сверх остатка и попытка вернуть средства до списания дают HTTP 400, неизвестный идентификатор даёт HTTP 404. Если другой запрос изменил списание между проверкой и записью, возможен HTTP 409. В этом случае заново запросите Charge и проверьте остаток.

### Спор по тестовому платежу

Подтвердите платёж с автоматическим списанием, передав `payment_method=pm_card_createDispute`. Платёж завершится успешно, в Charge появится `disputed=true`. Запрос `GET /v1/disputes` вернёт новый спор первым. Проверьте в `GET /v1/disputes/{id}` поля `payment_intent`, `charge`, сумму, валюту, причину `fraudulent` и статус `needs_response`. Отправка доказательств и разрешение спора в этом примере не моделируются.

### Проверка Stripe Radar

При подтверждении платежа с автоматическим списанием укажите `payment_method=pm_card_riskLevelElevated`. В PaymentIntent и Charge появится один и тот же идентификатор `review`, а поле `outcome.risk_level` у Charge получит значение `elevated`. Откройте `GET /v1/reviews/{id}` или список `GET /v1/reviews`. Проверка останется открытой с причиной `rule`. Это заранее заданный сценарий, реальная оценка риска не выполняется.
