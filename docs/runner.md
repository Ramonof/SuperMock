# Локальный запуск сервисов

Команды `run` и `serve` запускают HTTP-заглушки прямо из папки проекта. Не нужны база данных, подключение к серверу управления или `SUPERMOCK_TOKEN`. Соберите CLI из корня репозитория.

```powershell
go build -o supermock.exe ./cmd/record
.\supermock.exe run --wiremock-dir .wiremock
```

По умолчанию CLI читает `.wiremock/wiremock.yaml`. Для другого расположения можно передать `--config путь/к/файлу.yaml`. Флаг `--profile dev` или `-p dev` имеет приоритет над `WMC_RUN_PROFILE` и применяет соседний файл `wiremock-dev.yaml`. В профиле перечислите все ключи базовых сервисов и задайте `{}` тем, у которых ничего не меняется.

Пример `.wiremock/wiremock.yaml` для двух сервисов приведён ниже.

```yaml
services:
  orders:
    name: Orders API
    type: REST
    path: ./orders
    port: 8001
  billing:
    type: Unstructured
    port: -1
```

В каждую папку сервиса положите `stub-mappings.yaml`. Вместо `path` по умолчанию используется ключ сервиса. Подходят выгрузки CLI и пакеты из локальной записи. Для первого запуска можно поместить следующий пример в `orders/stub-mappings.yaml`, а в `billing/stub-mappings.yaml` записать `mappings: []`.

```yaml
mappings:
  - request: {method: GET, urlPath: /orders/42}
    response:
      status: 200
      body: 'Order 42 is ready'
```

Сервис доступен по адресу `http://127.0.0.1:8001/orders/42`. У каждого сервиса свой порт, поэтому префикс проекта не нужен. Адреса печатаются после успешного открытия всех портов. Значение `-1` выбирает свободный порт. Для HTTPS укажите `https.port`. Через `https.certificate.pem` можно передать PEM-файл с сертификатом и закрытым ключом. Для работы только по HTTPS опустите обычный `port`. Остановка выполняется через Ctrl+C.

Оба протокола одного сервиса используют общие сценарии. Состояние разделено между сервисами и хранится в памяти до завершения процесса. Работают сопоставление HTTP-запросов, шаблоны, задержки и имитация ошибок. Локальный запуск не подключает проектные вебхуки и именованные лимиты запросов. Пакеты с такими правилами отклоняются при загрузке. Для GraphQL доступны HTTP-заглушки. Для unary gRPC используйте локальный набор дескрипторов и JSON, как показано ниже.

См. документацию WireMock Cloud о [локальном запуске](https://docs.wiremock.io/cli/local-playback) и [профилях](https://docs.wiremock.io/concepts/profiles).

## Запросы gzip

В HTTP-сервисах Runner условия, шаблоны и Java-расширения получают распакованное тело запроса. Runner распознаёт `Content-Encoding: gzip` и `x-gzip`. При отсутствии заголовка проверяются первые два байта, как в [адаптере WireMock](https://github.com/wiremock/wiremock/blob/3.13.1/src/main/java/com/github/tomakehurst/wiremock/servlet/WireMockHttpServletRequestAdapter.java). Другие кодировки и их цепочки передаются без изменений.

Входной поток gzip и результат распаковки по отдельности ограничены 20 МиБ. При превышении лимита возвращается HTTP 413, при повреждении потока — HTTP 400. Проверки выполняются до выбора заглушки. Для сопоставления тела действуют и обычные лимиты выбранного режима. Прокси сохраняет исходные байты неизменённого запроса. При замене тела фильтром и сохранении `Content-Encoding: gzip` новое тело сжимается перед отправкой.

## Ответы из файлов

В `run` и `serve` можно указать статический путь к телу ответа. Например, для `orders/stub-mappings.yaml` положите текст `Заказ {{request.method}}` в `orders/__files/messages/order.txt` и добавьте правило.

```yaml
mappings:
  - request: {method: GET, urlPath: /orders/42}
    response:
      status: 200
      bodyFileName: messages/order.txt
      transformers: [response-template]
```

При `GET /orders/42` клиент получит `Заказ GET`. Для двоичного файла уберите `response-template`. UTF-8 без нулевых байтов загружается как текст, двоичное содержимое передаётся через `base64Body`. Пустой файл допустим. Общий размер пакета после подстановки ограничен 20 МиБ, число разных файлов — 4096.

Как и при [импорте проекта WireMock Cloud](https://docs.wiremock.io/import-export/wiremock), путь задаётся относительно `__files`. Разделитель каталогов — `/`. Переменные в пути, переходы к родителю, символические ссылки и одновременное указание нескольких тел отклоняются. Прямой доступ к каталогу через HTTP не открывается.

Изменения в используемых файлах подхватываются через `--watch` и `POST /v1/serve/reload`, в том числе при подключённых Java-расширениях. Если файл пропал, сервис сохраняет последнюю рабочую версию. Изменения в остальных файлах не сбрасывают состояние сценариев.

## Обновление без перезапуска

При запуске через `serve` процесс открывает дополнительный локальный порт управления. Его можно задать через `WMC_ADMIN_PORT` или `--admin-port`. По умолчанию выбирается свободный порт. Команда `run` открывает порт управления только при явном `--admin-port`. Значение `0` отключает его, `-1` автоматически выбирает свободный порт.

```powershell
.\supermock.exe serve --admin-port 9090
Invoke-RestMethod -Method Post -Uri http://127.0.0.1:9090/v1/serve/reload
```

[Метод обновления Runner](https://docs.wiremock.io/runner/serve) проверяет `stub-mappings.yaml` каждого сервиса и возвращает массив `results`. В каждой записи указаны `service` и `outcome`. Неизменённая конфигурация даёт `unchanged` и сохраняет состояние сценариев. Новая корректная конфигурация даёт `reloaded` и запускает сценарии заново. Начатые запросы завершаются на прежней версии.

При ошибке загрузки возвращаются `failed` и `error`, сервис продолжает работать с последней загруженной версией. Остальные сервисы обновляются независимо. Итоговый HTTP-статус при наличии ошибок — 500, при успехе — 200. Для смены портов или профиля перезапустите процесс.

### Автоматическое обновление

Флаг `--watch` или `-w` включает проверку содержимого файлов два раза в секунду. Можно начать с пустой папки сервиса и создать `stub-mappings.yaml` уже после запуска. При временном удалении или ошибке разбора файла предыдущие правила продолжают действовать. Чтобы намеренно убрать все заглушки, сохраните корректный пакет `mappings: []`. Ручное обновление и фоновая проверка используют одну очередь.

## Динамическое состояние

Встроенный HTTP-движок `run` и `serve` выполняет [require-state и change-state](wiremock-state.md) без подключения к PostgreSQL. Для одного сервиса HTTP и HTTPS используют общие данные. Другие сервисы имеют собственные контексты. Поддерживаются `state`, `listState`, `stateContext` и переменные `REQUEST_VAR`.

Изменения одного ответа публикуются вместе. Ошибка шаблона или отмена до фиксации отбрасывает изменения. Лимит сервиса составляет 10 000 ключей и 16 МиБ суммарного размера контекстов, ключей и значений. Данные остаются в памяти до остановки или успешной замены правил этого сервиса. Неудачное обновление и перезагрузка без изменений сохраняют значения.

В режиме `--wiremock-jar` правила состояния обрабатывает выбранная Java-сборка и её расширения.

## Источники CSV

Добавьте раздел `data_sources` на верхнем уровне `wiremock.yaml` рядом с `services`. Это пример локального описания SuperMock.

```yaml
data_sources:
  stock:
    name: Stock
    type: CSV
    cloud_id: inventory42
    file: data-sources/stock.csv
    columns:
      - {name: sku, type: STRING}
      - {name: qty, type: INTEGER}
```

Путь `file` задаётся относительно папки манифеста. Без него используется `data-sources/<ключ>.csv`. Для примера сохраните в файле две строки `sku,qty` и `box,12`. В `stub-mappings.yaml` добавьте следующую заглушку.

```yaml
mappings:
  - request:
      method: GET
      urlPath: /stock
      customMatcher:
        name: data-exists
        parameters:
          id: stock
          query: "sku = '{{request.query.sku}}' AND qty > 2"
    response:
      headers: {Content-Type: application/json}
      body: '{{{data.items}}}'
      transformers: [response-template]
```

Запрос `GET /stock?sku=box` вернёт массив с числом `12` в поле `qty`. Значение `id` ищется сначала среди локальных ключей, затем среди `cloud_id`. Одно описание источника можно использовать в нескольких сервисах.

Неверное описание столбцов останавливает запуск. Если файл отсутствует или испорчен, выводится предупреждение. Связанные заглушки пропускаются, остальные остаются доступны. Для `DATABASE` локальный Runner не открывает подключений и также пропускает эти заглушки. Порядок и названия столбцов должны совпадать с заголовком CSV. Короткая строка дополняется пустыми значениями, которые разрешены только для `STRING`. Локальные лимиты SuperMock — 2 МиБ, 10 000 строк и 128 столбцов на файл.

С `--watch` Runner проверяет CSV каждые 500 мс. Сохранённый файл становится доступен всем связанным сервисам после проверки всех строк. При ошибке чтения или проверки остаётся последняя рабочая версия. Файл, которого не было при запуске, можно создать позже. Обновление CSV сохраняет состояние сценариев. Ручной `POST /v1/serve/reload` перечитывает только заглушки.

## Запуск из окружения

При запуске без аргументов `WMC_RUNNER_ENABLED=true` выбирает режим `serve`. Режим можно задать явно через `WMC_DEFAULT_MODE=serve` или `record-many`. Значение `WMC_RUNNER_ENABLED=false` отключает автоматический выбор. Явная команда имеет приоритет.

Команды `serve` и `run` принимают `WMC_RUN_WIREMOCK_DIR`, `WMC_RUN_CONFIG`, `WMC_RUN_PROFILE` и `WMC_RUN_WATCH`. Для `serve` можно задать `WMC_ADMIN_PORT`. Параметры командной строки имеют приоритет над переменными окружения, включая `-w=false` и выбор файла вместо каталога.

Запись принимает `--max-batch-bytes` в байтах или с единицей размера. Например, `128MB` и `"128 MB"` задают 128 000 000 байт, а `128MiB` — 134 217 728 байт. При отправке в проект действует дополнительный лимит HTTP-импорта в 5 МиБ.

Для `record-many` используйте префикс `WMC_RECORD_MANY_` и имена `WIREMOCK_DIR`, `CONFIG`, `PROFILE`, `LOCAL`, `INCLUDE_SERVICES`, `IMPORT_CONFIG_FILE`, `MAX_BATCH_REQUESTS` и `MAX_BATCH_BYTES`. Например, `WMC_RECORD_MANY_INCLUDE_SERVICES=orders,cart` включает запись двух сервисов и оставляет остальные в режиме пересылки. Команда `many` по-прежнему читает только свои параметры.

## Сохранение пакетов во время записи

В командах `record` и `record-many` флаг `--batch-size 100` равнозначен `--max-batch-requests 100`. Лимит задаётся в запросах. Если он равен нулю, количество запросов не ограничивает пакет. Для ограничения размера в байтах используйте `--max-batch-bytes`.

```sh
go run ./cmd/record record-many --local --max-batch-requests 100 --admin-port 9999
curl -X POST http://127.0.0.1:9999/v1/record-many/flush
```

Порт управления можно указать через `WMC_ADMIN_PORT`. В режиме `WMC_DEFAULT_MODE=record-many` без аргументов выбирается свободный порт, при явной команде `record-many` задайте порт самостоятельно. Значение `-1` выбирает свободный порт, `0` отключает управление.

`POST /v1/record-many/flush` отправляет накопленные записи HTTP и gRPC. Без пакетной записи данные сохраняются сразу. Повторный вызов для пустого пакета безопасен. Если один из сервисов недоступен, остальные сохраняют записи, а сервер возвращает HTTP 500. После восстановления повторите запрос. При штатной остановке SuperMock также пытается записать оставшиеся пакеты.

## Переключение без перезапуска процесса

Запустите `go run ./cmd/record` без аргументов с `WMC_RUNNER_ENABLED=true` и `WMC_ADMIN_PORT=9999`. Режимы используют свои настройки окружения и один порт управления на `127.0.0.1`. Для записи и воспроизведения в одном каталоге настройте один и тот же `wiremock.yaml` с `target`, `path` и портом сервиса.

```sh
curl -X PUT http://127.0.0.1:9999/v1/mode -H "Content-Type: application/json" -d '{"mode":"record-many","config":{"local":"true","max-batch-requests":"100"}}'
curl -X POST http://127.0.0.1:9999/v1/record-many/flush
curl -X PUT http://127.0.0.1:9999/v1/mode -H "Content-Type: application/json" -d '{"mode":"serve","config":{"watch":"true"}}'
```

Значения `config` передаются строками. Оба режима принимают `profile` и заранее заданный для режима `wiremock-dir`. Для `serve` доступен `watch`, для `record-many` — `local`, `include-services`, `max-batch-requests` и `max-batch-bytes`. Смена каталога и порта управления через HTTP запрещена.

При переключении SuperMock завершает текущие запросы и сохраняет остаток пакета. Ошибка конфигурации возвращает HTTP 400 до остановки сервисов. Если новый порт занят, Runner пытается восстановить предыдущие обработчики с их состоянием. При выборе свободных портов (`-1`) новые адреса печатаются при каждом запуске. Явные команды `run`, `serve` и `record-many` работают в одном режиме.

После частичного сбоя в очереди и в аварийной копии остаются только записи без подтверждения. Это относится и к поштучной записи, и к пакетам, которые пришлось разделить из-за конфликтов.

## Локальный unary gRPC

```yaml
services:
  health:
    type: gRPC
    path: health
    port: 50051
```

В каталоге `health` рядом с `wiremock.yaml` должны находиться `grpc.dsc` и `grpc-stubs.json` из выгрузки SuperMock. Первый файл — бинарный protobuf FileDescriptorSet с зависимостями. Второй — массив заглушек в формате SuperMock. Для сервиса проверки состояния подойдёт следующий пример.

```json
[
  {"path":"grpc.health.v1.Health.Check","response_body":"{\"status\":\"SERVING\"}"}
]
```

Правила с `request_matcher` проверяются до общих ответов, затем по возрастанию `id`. Поддерживаются шаблоны, метаданные, `status_code` и `status_reason`. Для TLS настройте `https.port`. Можно использовать временный сертификат localhost, `https.certificate.pem` с сертификатом и ключом или `https.certificate.keystore`. В режиме `--watch` и при запросе `POST /v1/serve/reload` Runner проверяет оба файла и применяет их вместе. Если проверка завершается ошибкой, текущая версия продолжает отвечать. При первом запуске нужны оба файла, даже с `--watch`. Потоковые методы не поддерживаются.

## Язык календарных значений CSV

Для столбцов `DATE`, `TIME`, `TIME_TZ`, `DATETIME` и `DATETIME_TZ` с заданным форматом можно указать язык. Например, `{name: due, type: DATE, format: d MMMM yyyy, locale: ru-RU}` разберёт «29 февраля 2024». В фильтре пишите значения на том же языке. Сортировка учитывает календарный порядок, а в ответ попадает исходная строка.

## Общий сертификат HTTPS

В `wiremock.yaml` можно объявить один PEM-файл для всех сервисов с разделом `https`. Путь отсчитывается от папки манифеста.

```yaml
global:
  https:
    certificate: {pem: local.pem}
services:
  orders:
    https: {port: 8443}
  payments:
    https:
      port: 9443
      certificate: {pem: payments.pem}
  status:
    port: 8100
```

Здесь `orders` использует `local.pem`, `payments` — собственный `payments.pem`. Сервис `status` работает по HTTP. Если профиль заменяет только порт HTTPS, сертификат сервиса сохраняется. Правило действует для `run`, `serve` и записи HTTP через `record-many`.

### Хранилища PKCS#12 и JKS

Для `run`, `serve` и HTTPS-прокси `record-many` укажите путь к файлу PKCS#12 или Java KeyStore (JKS) относительно манифеста или абсолютный путь. В этом примере `orders` использует ключ `default`, а `payments` выбирает другой ключ в том же хранилище. Без `alias` в PKCS#12 выбирается первая пара ключа и сертификата. В JKS выбирается первый ключ по алфавиту имён. Записи только с доверенными сертификатами пропускаются. Для JKS задайте одинаковый пароль для хранилища и ключа.

```yaml
global:
  https:
    certificate:
      keystore: keys/services.p12
      password: "example-only"
      alias: default
services:
  orders:
    https: {port: 8443}
  payments:
    https:
      port: 8444
      certificate: {alias: payments}
```

Отдельный `keystore` у сервиса полностью заменяет общий. Для смены только ключа достаточно указать `alias` в сервисе или в его профиле. Поля `pem` и `keystore` нельзя сочетать. Если пароль неверный или ключ отсутствует, запуск останавливается. Максимальный размер файла составляет 16 МиБ. Используйте локальный конфигурационный файл с ограниченным доступом. Не добавляйте пароли и закрытые ключи в Git.

### Временный сертификат для localhost

Если у сервиса задан `https.port`, а локальный и общий сертификаты не настроены, Runner создаёт самоподписанный сертификат на семь дней. Один запуск использует общую пару ключей для таких сервисов. После перезапуска сертификат меняется. При ошибке загрузки явно указанного PEM запуск останавливается.

```yaml
services:
  orders:
    https: {port: 8443}
```

```powershell
.\supermock.exe run --tls-cert-out .\local-public.pem
```

В другом терминале можно проверить мок с этим сертификатом.

```powershell
curl.exe --cacert .\local-public.pem https://127.0.0.1:8443/orders/42
```

Флаг `--tls-cert-out` доступен в `run`, `serve` и `record-many`. Укажите новый путь, существующий файл не заменяется. CLI сохраняет только публичный сертификат. Закрытый ключ остаётся в памяти, системное хранилище доверия не меняется.

## Порт записи и профиль

```powershell
.\supermock.exe record https://example.org --out .\recordings -p random
.\supermock.exe record-many --wiremock-dir .wiremock -p dev --local
```

В `record` флаг `-p` задаёт порт локального прокси, как `--reverse-proxy-port` и `--port`. Значения `random`, `0` и `-1` выбирают свободный порт. Формат вызова без слова `record` по-прежнему поддерживается. В `record-many` флаг `-p` задаёт профиль и имеет приоритет над `WMC_RECORD_MANY_PROFILE`.

## Журнал HTTP и gRPC

Команды `record`, `record-many`, `run` и `serve` принимают `--request-log-level=off|summary|full`. Короткие варианты `-q` и `-v` выбирают `off` и `full`. Интерактивная запись с выводом в терминал использует `summary`. При перенаправлении вывода, в Runner и при воспроизведении журнал по умолчанию отключён. Для контейнера задайте `WMC_RECORD_MANY_REQUEST_LOG_LEVEL` или `WMC_RUN_REQUEST_LOG_LEVEL`. Явный флаг имеет приоритет.

```powershell
.\supermock.exe record https://api.example.org --out mappings --request-log-level=summary
.\supermock.exe serve --wiremock-dir .wiremock -v
```

На каждый завершённый запрос в stderr выводится одна строка JSON. В `summary` видны сервис, протокол, метод, путь без query, статус, размер ответа в байтах и время в микросекундах. Запросы к административному порту исключены.

В `full` добавляются параметры запроса, заголовки и прочитанные тела JSON и URL-форм до 16 КиБ каждое. Сжатые, неподдерживаемые и слишком большие тела пропускаются. Значения заголовков, кроме ограниченного набора служебных, и известные поля с паролями, ключами и токенами скрываются. Используйте тестовые данные. Путь, свободный текст и произвольные поля могут содержать личные данные и секреты. Выбор уровня не меняет содержимое сохранённых заглушек.

При записи и воспроизведении unary gRPC журнал содержит имя метода, код gRPC, размер ответа в формате protobuf и время обработки. Режим `full` добавляет входящие метаданные с фильтрацией значений и сообщения в формате JSON. Лимит 16 КиБ применяется и к protobuf, и к JSON. Текст ошибки остаётся доступным клиенту и в журнал не выводится.

## Сертификат клиента при записи

`record` и `record-many` принимают `-c client.pem` или `--client-certificate client.pem`. Файл PEM с сертификатом клиента и закрытым ключом используется для исходящих соединений с HTTPS-серверами, в том числе для gRPC через TLS. Путь в командной строке задаётся относительно рабочего каталога.

```powershell
.\supermock.exe record-many --config .wiremock/wiremock.yaml -c .\keys\client.pem
```

В `record-many` можно задать `WMC_RECORD_MANY_CLIENT_CERTIFICATE`. Явный флаг имеет приоритет. Общий сертификат применяется ко всем HTTPS-целям, в том числе при простом проксировании. Указывайте его только для доверенного набора сервисов. Если в манифесте у сервиса есть `cert` или `key`, используются его собственные параметры. Файл `ca` для проверки сервера по-прежнему задаётся отдельно для каждого сервиса.

### Клиентский сертификат из хранилища

Для исходящего mTLS в `record` и `record-many` укажите `--client-certificate-store` с путём к PKCS#12 или JKS. Этот вариант несовместим с флагами `-c`, `--client-certificate`, `--cert` и `--key`. Флаг `--client-certificate-store-alias` выбирает ключ. Для JKS используйте один пароль для ключа и хранилища.

Пароль принимает `--client-certificate-store-password`. Аргументы процесса могут попасть в историю терминала. Предпочтительно передавать пароль через переменную окружения из хранилища секретов.

```powershell
# Пароль уже задан в WMC_RECORD_CLIENT_CERTIFICATE_STORE_PASSWORD.
.\supermock.exe record https://api.example.org --out mappings --client-certificate-store .\keys\client.p12

# Пароль уже задан в WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE_PASSWORD.
.\supermock.exe record-many --local --client-certificate-store .\keys\clients.jks --client-certificate-store-alias orders
```

Для `record-many` путь и имя ключа также принимают `WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE` и `WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE_ALIAS`. Для `record` при явном выборе хранилища доступен `WMC_RECORD_CLIENT_CERTIFICATE_STORE_ALIAS`. Общий ключ используется только для HTTPS-целей без собственного `cert` или `key`. Проверка сервера использует системные корневые сертификаты или отдельно заданный `ca`.

## Файл значений команд

По [правилам WireMock CLI](https://docs.wiremock.io/cli/overview) приоритет у аргументов команды, затем у непустых переменных окружения, затем у YAML. Путь по умолчанию — `.wiremock/config.yaml` в текущем рабочем каталоге. Флаги `--wiremock-dir` и `--config` меняют только выбор манифеста. Для отдельного файла задайте [`WMC_VALUES_CONFIG_FILE`](https://docs.wiremock.io/runner/environment-variables). Отсутствующий файл по умолчанию допускается. Если путь задан явно, файл должен существовать. Допускается один документ размером до 1 МиБ.

```yaml
run:
  wiremock_dir: ./fixtures
  request_log_level: summary
  watch: true
record_many:
  include_services: orders,cart
  max_batch_requests: 20
  local: true
record:
  reverse_proxy_port: random
  request_log_level: off
import:
  to: 42
  import_config_file: ./rules.yaml
```

Команды `run` и `serve` используют раздел `run`. В нём работают параметры `WMC_RUN_*`, перечисленные выше. Раздел `record_many` соответствует параметрам `WMC_RECORD_MANY_*`. Для `record` доступны порт, уровень журнала, настройка подмены имени хоста, манифест, лимиты пакета, правила импорта и параметры клиентского сертификата. Для `import` поддерживаются `to` и `import_config_file`. Дефисы в длинных названиях заменяются подчёркиваниями. Настройки процесса `WMC_ADMIN_PORT`, `WMC_DEFAULT_MODE` и `WMC_RUNNER_ENABLED` задаются отдельно. Для паролей используйте окружение или защищённый файл за пределами репозитория.

### Вложенные команды

```yaml
mock_apis:
  list:
    output: json
    limit: 50
data_sources:
  list:
    query: inventory
open_api:
  push:
    file: ./openapi.yaml
    watch: true
```

Эквивалентные переменные — `WMC_MOCK_APIS_LIST_OUTPUT`, `WMC_MOCK_APIS_LIST_LIMIT`, `WMC_DATA_SOURCES_LIST_QUERY`, `WMC_OPEN_API_PUSH_FILE` и `WMC_OPEN_API_PUSH_WATCH`. Явные короткие флаги имеют тот же приоритет, что и длинные.

| Команда | Параметры YAML и окружения |
|---|---|
| `mock-apis list`, `data-sources list` | `page`, `limit`, `query`, `output` |
| `mock-apis create` | `type`, `hostname` |
| `mock-apis pull`, `mock-apis push` | `wiremock_dir`, `config`, `profile` и `into` для pull |
| `data-sources pull`, `data-sources push` | `file` |
| `open-api pull`, `open-api push`, `graphql pull`, `graphql push` | `file` и `watch` для push |
| `environments create` | `profile`, `config` |

Адрес управления `--api` и флаги `--force`, `--overwrite`, `--allow-empty` не берутся из файла значений. Используйте только доверенные настройки проекта. Они могут определять локальные файлы, которые CLI будет читать и публиковать.

## Проксирование отдельных заглушек

В `run` и `serve` разрешите каждый доверенный адрес явно при запуске. Параметр доступен как во встроенном Runner, так и в режиме Java. Флаг `--allow-proxy-origin` задаёт схему, имя хоста и порт для всех HTTP-сервисов процесса. Его можно повторять. Включить прокси через манифест, переменную окружения или HTTP API смены режима нельзя.

```powershell
.\supermock.exe run --allow-proxy-origin http://127.0.0.1:9000
```

Пример `stub-mappings.yaml` для локальной проверки. Запрос `GET /health` обслуживается на месте. Остальные запросы отправляются по адресу `http://127.0.0.1:9000/v1` с исходным путём и строкой запроса.

```yaml
mappings:
  - priority: 1
    request: {method: GET, url: /health}
    response: {status: 200, body: ready}
  - priority: 10
    request: {method: ANY, urlPattern: '.*'}
    response:
      proxyBaseUrl: http://127.0.0.1:9000/v1
      removeProxyRequestHeaders: [authorization, cookie]
      additionalProxyRequestHeaders: {X-Client: runner}
```

По умолчанию сервер назначения получает клиентские заголовки, включая данные авторизации и cookie. Разрешайте адрес только для доверенных правил и сервисов. `removeProxyRequestHeaders` удаляет поля, а `additionalProxyRequestHeaders` задаёт или заменяет их. Список `transformers: [response-template]` включает подстановку в базовый URL и добавляемые заголовки. `proxyUrlPrefixToRemove` удаляет указанный префикс пути.

Runner проверяет статический адрес при загрузке правил из YAML и Java-расширений `MappingsLoaderExtension`. Недопустимое изменение сохраняет предыдущие правила. После подстановки шаблона Runner проверяет конечный адрес до отправки и возвращает 403, если адрес не разрешён. Перенаправления передаются клиенту. Запрос и ответ ограничены 20 МиБ каждый, тайм-аут составляет 30 секунд. Стандартный клиент прокси в режиме Java предоставляет Runner. Если `ResponseDefinitionTransformerV2` превращает обычный ответ в прокси, этот клиент проверяет адрес по тому же списку. Без `--allow-proxy-origin` он возвращает 403 до отправки запроса. Эти ограничения не изолируют сам код JAR от сети. При включённом прокси нельзя использовать расширение, заменяющее `HttpClientFactory`.

### Замена адресов в ответе прокси

Если клиент должен продолжать запросы через Runner, добавьте в нужную заглушку настройку SuperMock `metadata.supermockRewriteOriginHostname`. По умолчанию она выключена.

```yaml
mappings:
  - request: {method: GET, urlPath: /catalog}
    metadata: {supermockRewriteOriginHostname: true}
    response: {proxyBaseUrl: http://127.0.0.1:9000}
```

В заголовках и текстовых ответах, включая JSON и XML, Runner заменяет адрес сервера назначения на фактический локальный адрес и порт. Схему определяет входящее соединение HTTP или HTTPS. Путь и параметры ссылки сохраняются. Заголовок `Host` клиента на подстановку не влияет. Двоичные, сжатые и частичные тела передаются без изменений. При обработке текста Runner удаляет исходные контрольные суммы и `ETag`.

## Java-расширения WireMock

Команда `serve` умеет подключать [расширения WireMock](https://docs.wiremock.io/runner/serve-mode-extensions) через ServiceLoader. Режим проверен на JDK 17 и WireMock Standalone 3.13.1. Задайте `JAVA_HOME` или добавьте `java` из JDK в PATH. Укажите путь к доверенному WireMock Standalone отдельно от каталога расширений.

```powershell
.\supermock.exe serve --wiremock-dir .wiremock --wiremock-jar C:\tools\wiremock-standalone-3.13.1.jar
```

Рядом с `wiremock.yaml` создайте каталог `extensions`. Поместите в него JAR расширения и его зависимости обычными файлами без символических ссылок и без `Class-Path` в манифесте. В JAR укажите полные имена классов в файлах ServiceLoader.

| Назначение | Файл внутри JAR |
| --- | --- |
| Реализация Extension | `META-INF/services/com.github.tomakehurst.wiremock.extension.Extension` |
| Фабрика расширений | `META-INF/services/com.github.tomakehurst.wiremock.extension.ExtensionFactory` |

Параметр `--wiremock-jar` разрешает выполнение локального Java-кода с правами пользователя. Выбирайте только доверенное ядро, расширения и пакеты правил. Отдельный процесс не является песочницей. По умолчанию CLI игнорирует каталог `extensions`. Включить режим из скачанного манифеста или HTTP-запроса смены режима нельзя.

Для собственных функций Handlebars реализуйте `TemplateHelperProviderExtension` и компилируйте JAR с той же версией WireMock Standalone, которую укажете в `--wiremock-jar`. В Standalone 3.13.1 интерфейс `Helper` находится в пакете `wiremock.com.github.jknack.handlebars`. Расширение использует его из ядра. Через `TemplateModelDataProviderExtension` можно добавить переменные, например `fixture.prefix`. В [тестовом расширении](../cmd/record/testdata/extensions/Fixture.java) функция `{{fixture-label fixture.prefix data.items.[0].sku}}` объединяет переменную расширения и значение из CSV.

Для каждого HTTP-сервиса Runner запускает отдельную JVM. Она обрабатывает `stub-mappings.yaml` через WireMock, в том числе фильтры, пользовательские условия, преобразователи и слушатели событий. Маршруты `AdminApiExtension` доступны под `/__admin/` на локальном порту сервиса. Встроенные операции администрирования WireMock закрыты. Перезагрузка правил через `--watch` и `/v1/serve/reload` сохраняет процесс и экземпляры расширений. Для обновления JAR перезапустите Runner. gRPC продолжает обслуживать SuperMock.

Расширение `MappingsLoaderExtension` может добавлять правила через `loadMappingsInto`. При запуске WireMock вызывает его один раз для каждого сервиса. При изменении пакета Runner заново загружает правила расширений этого сервиса и затем добавляет правила YAML. При одинаковом приоритете последнее правило имеет преимущество. Если загрузить пустой список `mappings: []`, останутся заглушки расширения. При конфликте идентификаторов или отказе `StubLifecycleListener` во время добавления правила Runner восстанавливает предыдущие правила в порядке их добавления и возвращает сценарии к шагам до перезагрузки. Успешная замена YAML начинает сценарии заново. Изменения, которые расширение внесло в собственные данные или внешние системы, Runner отменить не может. Флаг `persistent` у заглушки YAML не создаёт вторую копию в рабочем каталоге JVM.

В этом режиме HTTP-сервисы используют семантику WireMock Standalone. Условия `data-exists` из `MappingsLoaderExtension` проходят ту же проверку, что и условия из YAML. Если в одном из запросов ошибка, оба набора правил сохраняют предыдущую рабочую версию. Для `customMatcher.name: data-exists` Runner применяет [условия CSV](#источники-csv) после фильтров WireMock. Идентификатором служит ключ источника или `cloud_id`. Преобразователь `response-template` получает выборку через `{{{data.items}}}`, `{{data.items.[0].sku}}` или `{{#each data.items}}`. При `matcherEnabled: false` пустая выборка даёт заглушке массив `[]`. Если сам источник недоступен, заглушка пропускается в обоих режимах Runner. Имя `data-exists` зарезервировано. При `--watch` обновление общей таблицы сохраняет процессы JVM и экземпляры расширений. Лимит одной выборки составляет 4 МиБ JSON, всех сохранённых выборок на запрос — 16 миллионов символов (16 × 1 048 576). Если фильтр `data-exists` читает тело запроса (например, `request.body` или `jsonPath request.body`), Runner принимает до 1 МиБ включительно. При превышении лимита он возвращает HTTP 413. Для фильтров, которым тело не нужно, этот лимит не применяется.

В Java Runner повторяющиеся cookie доступны в порядке запроса, в том числе при наличии нескольких заголовков `Cookie`. Для `Cookie: item=first; item=box` выражение `{{request.cookies.item}}` выводит `first`, а `{{request.cookies.item.[1]}}` выводит `box`. Тот же индекс можно использовать в фильтре `data-exists`.

В режиме Java поля `application/x-www-form-urlencoded` доступны фильтрам, расширениям и `request.formParameters`. Runner декодирует имена и значения в кодировке из `Content-Type` (по умолчанию UTF-8), сохраняет повторения и пустые значения. Query-параметры обрабатываются отдельно. Некорректное процентное кодирование и более 10 000 полей дают HTTP 400.

Для `multipart/form-data` Java-фильтры получают именованные части через `getPart` и `getParts`. В `multipartPatterns` можно проверять заголовки, JSON и двоичное содержимое. Исходное тело сохраняется, разбор выполняет WireMock. Runner отклоняет запрос с HTTP 400, если отсутствует граница частей, нарушен формат либо число частей превышает 1000.

Статические `bodyFileName` подставляются перед передачей пакета в JVM. Запросы передаются последовательно в JVM каждого сервиса через стандартные потоки, без отдельного сетевого порта. Лимит тела запроса составляет 20 МиБ, лимит сериализованного ответа с кодированием Base64 составляет 32 МиБ. После зависания обработчика дольше 45 секунд CLI завершает дочерний процесс. Для восстановления перезапустите Runner. Поддерживается `chunkedDribbleDelay` от 1 до 10 000 порций на интервале от 1 до 60 000 мс. Для `EMPTY_RESPONSE`, `MALFORMED_RESPONSE_CHUNK`, `RANDOM_DATA_THEN_CLOSE` и `CONNECTION_RESET_BY_PEER` используется тот же механизм, что и для REST. При HTTP/2 прерывается только текущий поток.

### Проверка с тестовым JAR

[Тестовый пример](../cmd/record/testdata/extensions/Fixture.java) содержит фабрику с отдельным счётчиком для каждого сервиса, маршрутом `GET /__admin/stats`, условием `fixture-header` и преобразователем `fixture-transform`. Фильтр `Fixture$Filter` загружается напрямую. Чтобы запустить интеграционный тест, укажите `JAVA_HOME` и путь к проверенному JAR ядра.

```powershell
$env:SUPERMOCK_TEST_WIREMOCK_JAR = 'C:\tools\wiremock-standalone-3.13.1.jar'
go test ./cmd/record ./internal/runnerext -run TestRunnerExtensions -count=1 -v
```
