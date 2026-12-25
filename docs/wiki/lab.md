[Вики SuperMock](README.md) · [Карта интерфейса](../frontend-coverage.md)

# Практикум. SuperMock Lab

После [запуска](quickstart.md) откройте **Projects → SuperMock Lab**. Найдите номер в адресе `/project/{id}`. Ниже для примера используется `2`. В существующей базе номер может отличаться. Поддомен `demo.mock.localhost` ведёт в первый проект, поэтому для лаборатории используйте путь с ID.

## Данные, состояние и задержки

```sh
curl http://localhost:8080/projects/2/lab/products
curl -i -X POST http://localhost:8080/projects/2/lab/checkout
curl -i -X DELETE http://localhost:8080/projects/2/lab/checkout
curl -i http://localhost:8080/projects/2/lab/limited
```

| Запрос | Результат на чистой базе | Где посмотреть |
| --- | --- | --- |
| Список товаров | Два товара с кодами `A1` и `B2` | **Endpoints → Tools → Show CSV sources → products** |
| Оплата | HTTP 201, переход `Started → Paid` | **State & scenarios → Checkout** |
| Сброс | HTTP 200, возврат в `Started` | **State & scenarios** |
| Ограниченный маршрут | Задержка 100 мс, лимит `lab-limit`. При быстрых повторениях возможен 429 | **Endpoints → Settings → Rate limits** |

После оплаты повторите POST до сброса. Правило требует `Started`, поэтому второй вызов не совпадёт. Сравните два события в **Request log**.

## Три описания API

- В **Overview → GraphQL** откройте схему. Выполните следующий запрос. В ответе будет `data.products`. Значения формирует генератор GraphQL, CSV используется отдельно в HTTP-заглушке.
- В **Overview → gRPC** выберите `lab.Catalogue.Get`. Отправьте `{"sku":"A1"}`. Ожидается `{"sku":"A1","title":"Tea"}`. В **Protobuf files** скачайте описание сервиса. Этот пример всегда возвращает один товар.
- В **Endpoints → OpenAPI** посмотрите контракт. Откройте `http://localhost:5173/portal/2` с правильным ID. Справка проекта опубликована для учебных данных. Включён режим предупреждений, поэтому можно создавать маршруты вне контракта.

```sh
curl -G http://localhost:8080/projects/2/graphql --data-urlencode 'query={products{sku title}}'
```

## Поиск по меткам

Откройте **Endpoints → Tools → WireMock mappings → Search by metadata**. Задайте путь `$.suite` и значение `checkout`. Нажмите **Find mappings**. В исходном проекте найдутся оба правила оплаты и сброса. Сравните их условия в редакторе.

Для проверки удаления, импорта с заменой или настройки сбоев создайте копию на основе отдельного файла. Настройки SuperMock Lab сохраняются при перезапуске. [Подключения, требующие настройки](integrations.md).

## Swagger Petstore

В **Projects → Swagger Petstore** откройте **Find pets by status without results**. В **Advanced** проверьте условие `status = sold` и приоритет 1. Уберите параметр из запроса, чтобы увидеть предупреждение о нарушении контракта в **Request log**. [Примеры вызовов и адреса](../demo.md).
