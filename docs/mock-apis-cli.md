# Управление mock API из командной строки

Соберите CLI командой `go build -o supermock.exe ./cmd/record` и передайте [токен](sso.md) через `SUPERMOCK_TOKEN`. По умолчанию команды обращаются к `http://127.0.0.1:8080`. Для удалённой установки укажите `--api https://supermock.example.org`.

## Найти доступные проекты

```powershell
.\supermock.exe mock-apis list
.\supermock.exe mock-apis list --query "оплата" --page 2 --limit 10 -o json
```

Команда получает доступные аккаунту проекты, фильтрует их по подстроке без учёта регистра и сортирует по ID. Нумерация страниц начинается с 1. По умолчанию выводится 20 строк. В JSON поле `mockApis` содержит текущую страницу, `total` — число совпадений на всех страницах. Для этих команд файлы `record.yaml` и `wiremock.yaml` не нужны.
