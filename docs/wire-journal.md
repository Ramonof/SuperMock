# HTTP-журнал в формате WireMock Cloud

Базовый путь `/api/v1/mock-apis/{project_id}/requests`. Доступен также через `/api/v1/projects/{project_id}/requests`. Нужна авторизация SuperMock и право чтения проекта. Журнал gRPC доступен отдельно через `stub-requests`.

## Подсчёт

[POST /count](https://docs.wiremock.io/api-reference/requests/count-requests-by-criteria) принимает один JSON-объект до 1 МиБ без повторов ключей и параметров в строке запроса. Например, `{"method":"GET","urlPath":"/orders"}` возвращает `{"count":4}` при четырёх совпадениях. Пустой объект выбирает все HTTP-запросы.

Путь доступен всегда для `urlPath`, `urlPathPattern` и `urlPathTemplate`. Полный `url` с параметрами, заголовки, cookies и тело проверяются только по сохранённым данным. Включение записи не восстанавливает сведения о прошлых запросах.
