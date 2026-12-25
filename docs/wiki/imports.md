[Вики SuperMock](README.md) · [Карта интерфейса](../frontend-coverage.md)

# Импорт и перенос проектов

| Что есть на входе | Где начать |
| --- | --- |
| Экспорт WireMock или ZIP для нового проекта | **Projects → Import project** |
| JSON, ZIP или папка для существующего проекта | **Endpoints → Tools → Import WireMock / Import WireMock folder** |
| Большой файл, нужен статус обработки | **Endpoints → Tools → Import jobs** |
| Полная замена правил | **Endpoints → Tools → Replace mappings** |
| Набор правил для слияния по ID | **Endpoints → Tools → WireMock mappings → Merge a mappings export** |
| HAR, Postman, Mountebank | Соответствующая кнопка в **Import & export** |
| Спецификация OpenAPI | **API contracts → Import OpenAPI** |

## Пример с фоновым заданием

Сохраните файл `ping.json` и выберите его в **Import jobs → Background import**.

```json
{"mappings":[{"name":"Ping","request":{"method":"GET","urlPath":"/ping"},"response":{"status":200,"body":"pong"}}]}
```

Оставьте исходные ID либо выберите поведение при совпадении запросов. Доступны пропуск, замена ответа, создание правила с более высоким приоритетом и группировка в сценарий. Правила преобразования задаются массивом в **Transform requests before import**. Для Mountebank используйте стандартный режим без преобразований.

Нажмите **Start import**. Сохраните ID задания. Окно можно закрыть. Чтобы вернуться к результату, в том же проекте введите ID и нажмите **Check status**. Сервер хранит результаты в памяти не дольше часа. Перед повторным импортом после перезапуска проверьте список заглушек. При успехе запрос `GET /ping` вернёт `pong`.

## Полная замена

Нажмите **Read current version**, скачайте резервную копию и выберите новый файл. Подтвердите **Replace all mappings**. Если сервер ответил 412, скачайте новую версию и сравните её со своей. Не перезаписывайте параллельные изменения вслепую.

При импорте Mountebank с несколькими сервисами проверьте имя и порт в списке и нажмите **Import selected service**. В загрузку попадёт только выбранная конфигурация.

Подробнее — [форматы и ограничения](../mappings-api.md) и [импорт через CLI](../cli-import.md).
