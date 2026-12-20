# Динамическое состояние WireMock Cloud

SuperMock читает и выдаёт правила в формате [OpenAPI WireMock Cloud](https://docs.wiremock.io/api-reference/openapi.yaml). Модель контекстов описана в [Dynamic State Basics](https://docs.wiremock.io/dynamic-state/overview).

## Условия выбора заглушки

`request.customMatcher` с именем `require-state` проверяет все условия до изменения состояния. Например, следующая заглушка отвечает только для открытой корзины текущей сессии.

```json
{
  "request": {
    "method": "GET",
    "urlPath": "/basket",
    "customMatcher": {
      "name": "require-state",
      "parameters": {
        "requirements": [
          {"context": "{{request.headers.Session}}", "key": "status", "equalTo": "open"},
          {"context": "{{request.headers.Session}}", "key": "closed", "absent": true}
        ]
      }
    }
  },
  "response": {"body": "available"}
}
```

Ключ задаётся строкой без шаблона. Без `context` используется контекст проекта. Поддерживаются до 100 условий, включая сравнение строк, чисел, дат, JSON и XML. Сохранённая пустая строка отличается от отсутствующего ключа.

Старые экспорты с `metadata.supermockStateMatchers` по-прежнему читаются. SuperMock сохраняет это поле для шаблонных ключей и при занятом слоте `customMatcher`, например для `data-exists`. Одновременное задание двух списков условий состояния отклоняется.

## Изменения состояния

`serveEventListeners` принимает обработчик `change-state`. Операции выполняются по порядку. В этом примере переменная `local` существует только в текущем запросе. В контексте сессии сохраняется значение ключа `item`.

```json
{
  "request": {"method": "POST", "urlPath": "/basket"},
  "response": {"body": "{{local}}", "transformers": ["response-template"]},
  "serveEventListeners": [{
    "name": "change-state",
    "parameters": {"operations": [
      {"operation": "REQUEST_VAR", "key": "local", "value": "{{request.body}}"},
      {"operation": "SET", "context": "{{request.headers.Session}}", "key": "item", "value": "{{local}}"}
    ]}
  }]
}
```

`DELETE` удаляет ключ, а `DELETE_CONTEXT` очищает контекст целиком. Для `SET`, `DELETE` и `DELETE_CONTEXT` обязательно поле `context`. Пустая строка выбирает контекст проекта. Отсутствующее поле или `null` дают ошибку валидации.

При импорте несколько списков операций объединяются по порядку, до 100 операций на заглушку. При экспорте они записываются одним обработчиком. Вебхуки сохраняются отдельно. Старое поле `metadata.supermockStateOperations` принимается только без `change-state`.

## Фильтрация журнала по состоянию

`POST /requests/find`, `/count` и `/remove` принимают `customMatcher` типа `require-state`. Условия применяются к **текущему состоянию проекта на момент поиска**. Исторические значения ключей в журнале не хранятся.

Выражение контекста вычисляется по каждой записи. Можно использовать параметры `urlPathTemplate`, сохранённые заголовки, параметры, cookies и тело. Если выражению нужен незаписанный заголовок или тело, запись пропускается. Заголовок, отсутствие которого было зафиксировано, доступен шаблону как пустое значение.

Выражение контекста по умолчанию и запрошенные ключи считываются из одного снимка PostgreSQL. При превышении 10 000 значений или 16 МиБ запрос отклоняется до удаления записей.

## Состояние в выражении выбора

В `Request match expression` доступны `state` и `listState`. Например, `{{eq (state request.path.id context='orders') 'ready'}}` выберет заглушку только при совпадении статуса заказа. При выборе между кандидатами одинаковые чтения повторно используют значение в пределах запроса. Действуют общие лимиты в 100 ключей или списков и 4 МиБ значений. При сбое хранилища сервер возвращает HTTP 500. Изменения состояния выполняются после выбора, а шаблон ответа видит обновлённые данные.
