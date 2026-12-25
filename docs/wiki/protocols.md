[Вики SuperMock](README.md) · [Карта интерфейса](../frontend-coverage.md)

# GraphQL и gRPC

## Проверить схему GraphQL

В **Overview → GraphQL** загрузите SDL или введите текст в **Schema definition (SDL)** и сохраните его. Минимальная схема — `type Query { greeting: String! }`. В **Test request** отправьте POST на `/graphql` с заголовком `Content-Type: application/json`.

```json
{"query":"{ greeting }"}
```

В ответе ожидается `data.greeting`. В **Generated values** настройте генерацию строк, идентификаторов и размер списков. Ручные правила позволяют вернуть определённый ответ для конкретного запроса. Запись GraphQL-вызовов открывает преобразование в заглушку из журнала. Учитывайте, что тексты операций и ответы могут содержать личные данные.

Схема, запись, валидация и генерация имеют общую ревизию. Если сервер сообщает о конфликте, скопируйте локальные изменения перед **Reload saved settings** и внесите их повторно поверх свежей версии.

## Подключить gRPC

В **Overview → gRPC → Protobuf files** добавьте один самостоятельный файл `.proto`. Пример для нового проекта

```proto
syntax = "proto3";
package training;
service Shop { rpc Get (Lookup) returns (Product); }
message Lookup { string sku = 1; }
message Product { string title = 1; }
```

Создайте правило для `training.Shop.Get` с успешным статусом и ответом `{"title":"Tea"}`. В тестере выберите этот метод и отправьте `{"sku":"A1"}`. Проверьте ответ и журнал gRPC. Если файл ссылается на другие схемы, соберите набор дескрипторов с импортами и загрузите через **Upload descriptor set**.

```sh
protoc --include_imports --descriptor_set_out=shop.dsc shop.proto
```

Для передачи всех схем проекта используйте **Download project descriptor set**. Для первого знакомства без компилятора откройте [лабораторию](lab.md).
