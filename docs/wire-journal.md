# HTTP-журнал в формате WireMock Cloud

Базовый путь `/api/v1/mock-apis/{project_id}/requests`. Доступен также через `/api/v1/projects/{project_id}/requests`. Нужна авторизация SuperMock и право чтения проекта. Журнал gRPC доступен отдельно через `stub-requests`.

## Ответы HTTP

После миграции 116 откройте **Show request log** и включите **Record HTTP responses (up to 1 MiB)**. Отдельный переключатель **Include binary request and response bodies** разрешает сохранять также двоичные и сжатые данные. Эти параметры применяются к новым событиям. Ответы видны всем читателям журнала и могут содержать чувствительные данные.

В `GET /api/v1/mock-apis/{project_id}/requests/{uuid}` поле `responseDefinition` содержит `body` или `base64Body` и разрешённые заголовки, если они записаны. Если тело не записано, оба поля отсутствуют. В списке `stub-requests` поле `response_uuid` даёт ссылку на событие с сохранённым ответом. В интерфейсе раскройте **Recorded response** у нужного события. Тело и заголовки загружаются при открытии. Подробнее о [лимитах и снимках журнала](wire-recordings.md).

## IP-адрес клиента

После миграции 111 откройте **Show request log** и включите **Record client IP addresses**. Нажмите **Recorded request data** у нового события, чтобы увидеть адрес. Через API в настройках проекта `/projects/{project_id}/journal-settings` можно включить `{"recordClientIp":true}`. По умолчанию адрес не записывается, даже если включён `recordOrigin`. Новые HTTP-события получают `request.clientIp`, а в деталях `stub-requests` адрес доступен в `request_fields.clientIp`. При работе за прокси это адрес прокси. Значения `Forwarded` и `X-Forwarded-For` не используются. Отключение записи не удаляет уже сохранённые адреса. Если адрес не записан, ключ отсутствует.

В интерфейсе выберите **Recorded client IP match** и укажите точный адрес или регулярное выражение. Фильтр действует и при удалении выбранных запросов. **Any address** снимает ограничение по адресу и оставляет остальные условия.

В SuperMock критерий [`clientIp` из WireMock](https://wiremock.org/docs/request-matching/) расширяет набор фильтров журнала. Для `/find`, `/count` и `/remove` передайте, например, `{"clientIp":{"equalTo":"192.0.2.7"}}` или `{"clientIp":{"matches":"2001:db8:.*"}}`. В `stub-requests` параметр `clientIp` принимает тот же JSON-объект сопоставления в URL-кодировке. Если адрес не записан, запрос не подходит под фильтр по IP, в том числе с отрицанием.

## Подсчёт

[POST /count](https://docs.wiremock.io/api-reference/requests/count-requests-by-criteria) принимает один JSON-объект до 1 МиБ без повторов ключей и параметров в строке запроса. Например, `{"method":"GET","urlPath":"/orders"}` возвращает `{"count":4}` при четырёх совпадениях. Пустой объект выбирает все HTTP-запросы.

Путь доступен всегда для `urlPath`, `urlPathPattern` и `urlPathTemplate`. Полный `url` с параметрами, заголовки, cookies и тело проверяются только по сохранённым данным. Включение записи не восстанавливает сведения о прошлых запросах.

## Список

[GET /requests](https://docs.wiremock.io/api-reference/requests/get-all-requests-in-journal) возвращает события от новых к старым. `since` задаёт строгую нижнюю границу времени в RFC 3339. `limit` ограничивает число событий, а `meta.total` показывает количество после фильтра по времени до применения лимита. Без `limit` возвращаются все события.

В каждом событии есть UUID, `request` и `responseDefinition` с фактическим статусом и признаком совпадения. Журнал не восстанавливает исходный шаблон ответа. Миграция 108 выдаёт UUID старым и новым записям во всех рабочих пространствах. Числовые ID в `stub-requests` сохраняются. На больших журналах обновление таблицы потребует времени и блокировки.

[GET /requests/{requestId}](https://docs.wiremock.io/api-reference/requests/get-request-by-id) принимает UUID из списка и возвращает то же событие. Неизвестный UUID, запись другого проекта или gRPC дают 404.

[DELETE /requests/{requestId}](https://docs.wiremock.io/api-reference/requests/delete-request-by-id) удаляет одно событие по UUID с правом записи. Успех возвращает 200, повторное удаление даёт 404.

## Поиск

[POST /find](https://docs.wiremock.io/api-reference/requests/find-requests-by-criteria) использует те же критерии и права, что и `/count`. Возвращает `requests` с данными запросов от новых к старым. Каждый элемент содержит UUID в `id`. Без совпадений массив пуст.

[GET /unmatched](https://docs.wiremock.io/api-reference/requests/find-unmatched-requests) возвращает только запросы, для которых не нашлось правила во время вызова. Настроенный ответ 404 не попадёт в список даже после удаления правила.

## Удаление по критериям

[POST /remove](https://docs.wiremock.io/api-reference/requests/remove-requests-by-criteria) требует права записи и возвращает только удалённые HTTP-запросы. При ошибке подготовки результата или неполном удалении транзакция откатывается. Чтобы случайно не очистить весь журнал, `{}` и один `{"method":"ANY"}` отклоняются с кодом 400.

## Очистка

[DELETE /requests](https://docs.wiremock.io/api-reference/requests/delete-all-requests-in-journal) очищает все HTTP-записи одного проекта, включая запросы без совпадений. Требуется право записи. Параметры и тело отклоняются с кодом 400, чтобы переданный по ошибке фильтр не привёл к полной очистке. Повторная очистка возвращает 200.

Для старых клиентов доступен [POST /reset](https://docs.wiremock.io/api-reference/requests/empty-the-request-journal) с такими же правами и ограничениями. В WireMock Cloud этот маршрут помечен как устаревший. Для новых интеграций используйте `DELETE /requests`.

Поиск, подсчёт и удаление поддерживают [условия по текущему состоянию проекта](wiremock-state.md#фильтрация-журнала-по-состоянию) и [условия по источникам данных](journal-data.md).
