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
