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
