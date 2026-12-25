[Вики SuperMock](README.md) · [Карта интерфейса](../frontend-coverage.md)

# Состояние и сценарии

**State & scenarios** показывает именованные сценарии проекта и контекст по умолчанию. В списке заглушек нажмите **Endpoints → Show scenarios**, а в открытой заглушке выберите **Scenarios** в боковой панели. Изменение общего контекста влияет на последующие запросы.

## Состояние заказа по ID

На стандартном домене выполните по порядку следующие вызовы.

```sh
curl http://demo.mock.localhost:8080/demo/orders/42
curl -X POST http://demo.mock.localhost:8080/demo/orders/42
curl http://demo.mock.localhost:8080/demo/orders/42
curl http://demo.mock.localhost:8080/demo/orders/43
curl -X DELETE http://demo.mock.localhost:8080/demo/orders/42
```

На чистой базе ответы покажут `pending`, `confirmed`, `confirmed`, `pending`, `pending`. Ключ берётся из `{{request.path.id}}`. Запись и чтение используют один контекст `demo.orders`. DELETE убирает значение для одного заказа. Если другие тесты уже меняли выбранные ID, сначала сбросьте каждый из них через DELETE.

## Именованный сценарий

В **SuperMock Lab → State & scenarios** найдите `Checkout`. Исходное состояние — `Started`. Вызов `POST /lab/checkout` переводит сценарий в `Paid`. Нажмите **Refresh states**. Вернуть состояние можно запросом `DELETE /lab/checkout` или через выбор состояния в интерфейсе.

Для имитации простого чередования ответов используйте `GET /demo/scenario` первого проекта. Этот пример последовательно возвращает 200 и 503. Условия ветвления удобнее описывать именованным сценарием.

Сброс всего проекта затрагивает другие тесты. Для параллельных сценариев разделяйте данные через контекст с идентификатором клиента. Подробнее о [контекстах и операциях](../wiremock-state.md).
