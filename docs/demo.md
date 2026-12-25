# Демо SuperMock

Запустите `task demo` из каталога проекта с работающим Docker и установленным Go. Без Go Task используйте `go run ./cmd/demo`. Команда применяет миграции, обновляет маршруты проекта SuperMock Demo и запускает интерфейс и API. Повторный запуск не дублирует маршруты. Используйте адреса, которые напечатает команда.

При запуске демо автоматически получает поддомен `demo`. При стандартных настройках откройте [проверку доступности](http://demo.mock.localhost:8080/demo/health) или [пример заказа](http://demo.mock.localhost:8080/demo/orders/42). Если задан `SUPERMOCK_MOCK_DOMAIN`, используйте этот домен вместо `mock.localhost`.

Повторный запуск сохраняет поддомен, если вы изменили его вручную. Если имя `demo` занято другим проектом, оно остаётся за ним. Адреса через `/projects/{id}` продолжают работать на основном хосте.

## Без входа

Откройте [песочницы](http://localhost:8080/sandboxes), выберите GitHub и нажмите Send request. В списке 15 сервисов. Попробуйте изменить текст запроса в Anthropic. Все ответы синтетические. [Продолжение сессии между запросами](sandboxes.md) позволяет создать и прочитать тестовую задачу.

## Заказ с состоянием

В PowerShell подставьте выведенный номер проекта вместо 1.

```powershell
$project = 1
$orders = "http://localhost:8080/projects/$project/demo/orders"
Invoke-RestMethod "$orders/42"
Invoke-RestMethod "$orders/42" -Method Post
Invoke-RestMethod "$orders/42"
Invoke-RestMethod "$orders/43"
Invoke-RestMethod "$orders/42" -Method Delete
```

У заказа 42 статус меняется с `pending` на `confirmed` и обратно, заказ 43 остаётся в исходном состоянии. В журнале проекта откройте запросы и сравните ответы. Другие примеры доступны по путям `/demo/users/42?view=summary` и `/demo/scenario` внутри проекта.

## В интерфейсе

Войдите в [SuperMock](http://localhost:5173) с данными AUTH_USER и AUTH_PASSWORD из локального файла окружения демо. На странице Projects выберите Start from a template и Built-in examples. Создайте, например, [GitHub, OpenAI или Okta](api-templates.md). Для [Google Sign-In и тестового SAML](identity-templates.md) нужна переменная `SUPERMOCK_DB_CONNECTION_KEY`. Команда генерирует её для нового файла окружения. Существующий файл остаётся без изменений. Не заменяйте используемый ключ, иначе ранее зашифрованные данные станут недоступны.

[Перенос между хостами](mock-hosts.md), [удалённый MCP](mcp.md), [корпоративный вход](sso.md) и [ИИ-ассистент](ai-assistant.md) настраиваются отдельно. Демо не требует внешних ключей и не отправляет запросы провайдерам ИИ.
