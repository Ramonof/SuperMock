[Вики SuperMock](README.md) · [Карта интерфейса](../frontend-coverage.md)

# Запуск демо

Понадобятся Docker с Compose v2, Go версии из [go.mod](../../go.mod) и, для короткой команды, [Go Task](https://taskfile.dev/). Запускайте из каталога с [Taskfile.yaml](../../Taskfile.yaml).

```sh
task demo
```

Если Task не установлен, выполните `go run ./cmd/demo`. Первый запуск скачивает образы и зависимости. Команда поднимает PostgreSQL, применяет миграции, загружает примеры и собирает API с интерфейсом.

1. Откройте [интерфейс](http://localhost:5173). Используйте `AUTH_USER` и `AUTH_PASSWORD` из локального `.env`. Не публикуйте этот файл.
2. В **Projects** откройте **SuperMock Demo**. Номер проекта напечатан в терминале. Проверьте `GET /demo/health` через **Test request** или [поддомен](http://demo.mock.localhost:8080/demo/health).
3. Вернитесь в **All projects** и откройте **SuperMock Lab**. [Практикум](lab.md) покажет, как протестировать каждый протокол.
4. Без учётной записи можно попробовать [публичные песочницы](http://localhost:8080/sandboxes).

```sh
curl http://demo.mock.localhost:8080/demo/health
docker compose ps
```

Ожидаемый текст ответа — `SuperMock demo is running`. Если домен переименован или занят, используйте `http://localhost:8080/projects/{id}/demo/health`. ID берите из терминала.

## Данные после перезапуска

Команда использует существующий `.env`. Если его нет, копирует `test.env` или создаёт настройки из `.env.example` со случайными секретами. Та же база используется повторно. Для экспериментов запускайте демо в отдельной копии с собственной базой.

Стандартные маршруты SuperMock Demo обновляются при повторном запуске. SuperMock Lab создаётся один раз. Изменения в уже существующем проекте с таким именем сохраняются. Чтобы остановить сервисы без удаления данных, выполните `docker compose stop`. Для продолжения подойдёт `docker compose start`.

Далее — [первая заглушка](first-stub.md) или [проверка установки](troubleshooting.md).
