# Проверка REST-сценария в браузере

Тест использует Chrome и реальный API. Запускайте его на временной базе: каждый прогон создаёт отдельный проект, заглушку и запись в журнале. Нужен UI из текущей версии проекта и учётная запись с правом создать проект.

Установите Playwright в Python-окружение для тестов и выберите установленный Chrome или Edge (`SUPERMOCK_E2E_BROWSER=msedge`).

```powershell
python -m pip install -r client2/my-app/e2e/requirements.txt
$env:SUPERMOCK_E2E_UI = "http://localhost:5173"
$env:SUPERMOCK_E2E_API = "http://localhost:8080"
$env:SUPERMOCK_E2E_USER = $env:AUTH_USER
$env:SUPERMOCK_E2E_PASSWORD = $env:AUTH_PASSWORD
python client2/my-app/e2e/test_rest_workflow.py
```

`SUPERMOCK_E2E_API` — адрес сервера без суффикса `/api/v1`. Временный стенд должен разрешать origin интерфейса в `CORS_ALLOWED_ORIGINS`. Тест входит через форму, создаёт проект, проверяет пустой список, добавляет REST-заглушку, вызывает её во второй вкладке и проверяет результат в журнале первой.

Для проверки прокси используйте отдельный пустой стенд, где первый проект получает ID 1. Перед запуском API передайте ему `SUPERMOCK_PROXY_ORIGINS='{"1":["http://127.0.0.1:8080"]}'`. Адрес должен вести на сам тестовый API из его сетевого пространства. Запускайте этот сценарий отдельно, чтобы ID проекта совпал с разрешением.

```powershell
$env:SUPERMOCK_E2E_PROXY_ORIGIN = "http://127.0.0.1:8080"
python client2/my-app/e2e/test_rest_workflow.py RestWorkflow.test_proxy_stub_editor
```

Сценарий создаёт обычную заглушку и через интерфейс настраивает прокси на неё. Он проверяет статус 202, передачу параметров и сохранение изменённого заголовка после перезагрузки. Разрешать проксирование на сам сервер следует только в изолированном тестовом окружении.

Для проверки остановки production-интерфейса выполните из корня проекта:

```powershell
docker build -t supermock-ui-test client2/my-app
$env:SUPERMOCK_UI_TEST_IMAGE = "supermock-ui-test"
python client2/my-app/e2e/test_container_shutdown.py
```

Тест запускает отдельный контейнер на свободном локальном порту, запрашивает HTML и проверяет код выхода после `docker stop`.

Для сквозной проверки доставки вебхуков в тестовом API укажите `SUPERMOCK_WEBHOOK_ORIGINS`, а для теста — `SUPERMOCK_E2E_WEBHOOK_ORIGIN` с тем же origin, доступным из процесса API. Приёмником служит вторая заглушка тестового проекта. Без этой настройки тест проверяет создание, сохранение и удаление вебхука в интерфейсе.

Для браузерной проверки MySQL 8.4 задайте `SUPERMOCK_E2E_MYSQL_PASSWORD` и при необходимости `SUPERMOCK_E2E_MYSQL_PORT` (по умолчанию 3306). Тестовому API должен быть доступен MySQL по адресу 127.0.0.1 на этом порту. В базе stock тестовый пользователь reader читает представление available_stock с одной строкой (sku = 'box', price = 7.25, note = NULL). Для шифрования паролей API требуется `SUPERMOCK_DB_CONNECTION_KEY`. Интеграционный Go-тест использует отдельную тестовую базу stock и переменные `SUPERMOCK_TEST_MYSQL_PASSWORD` и `SUPERMOCK_TEST_MYSQL_PORT`. В этой базе тест создаёт и удаляет собственные таблицу и представление.

Для проверки смены HTTP Basic на проверку заголовка в сценариях `test_project_membership` и `test_oidc_login` задайте `SUPERMOCK_E2E_MOCK_HEADER=1` для тестов и `SUPERMOCK_DB_CONNECTION_KEY` для сервера (случайные 32 байта в base64).

Для проверки OIDC при вызове моков задайте `SUPERMOCK_E2E_MOCK_OIDC=1` вместе с тестовым провайдером для `test_oidc_login`. На тестовом API разрешите `SUPERMOCK_MOCK_OIDC_ISSUERS=https://127.0.0.1:58443`. Одноразовый провайдер выдаёт короткоживущий JWT для аудиторий `orders` и `stock` по `/mock-client-token` и предназначен только для изолированной проверки.

Для `test_workspace_audit` нужен одноразовый экземпляр без настроенного назначения. Укажите `SUPERMOCK_E2E_AUDIT_CLI` (путь к собранному `./cmd/audit-delivery`) и `SUPERMOCK_E2E_AUDIT_DATABASE_URL` (та же временная PostgreSQL, что у тестового API). AWS CLI с поддержкой `AWS_ENDPOINT_URL` должен быть в PATH. Тест создаёт синтетические события и использует локальные HTTP-имитаторы STS и S3 с фиктивными ключами.

## Seeded lab

Use a fresh, disposable database and run `task demo` twice. Set `SUPERMOCK_E2E_UI`,
`SUPERMOCK_E2E_API`, `SUPERMOCK_E2E_USER` and `SUPERMOCK_E2E_PASSWORD` for that instance.
Set `SUPERMOCK_E2E_DEMO_ID` and `SUPERMOCK_E2E_LAB_ID` to the IDs shown for SuperMock Demo
and SuperMock Lab. From this directory run `python -m unittest test_demo_sandboxes test_demo_lab`.

Only on a disposable installation, set `SUPERMOCK_E2E_DEMO_WRITE=1` to exercise publishing,
signing, importing and replacing project data. These checks create projects and a workspace template.
