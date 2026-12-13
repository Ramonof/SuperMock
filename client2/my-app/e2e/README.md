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

Для проверки остановки production-интерфейса выполните из корня проекта:

```powershell
docker build -t supermock-ui-test client2/my-app
$env:SUPERMOCK_UI_TEST_IMAGE = "supermock-ui-test"
python client2/my-app/e2e/test_container_shutdown.py
```

Тест запускает отдельный контейнер на свободном локальном порту, запрашивает HTML и проверяет код выхода после `docker stop`.

Для сквозной проверки доставки вебхуков в тестовом API укажите `SUPERMOCK_WEBHOOK_ORIGINS`, а для теста — `SUPERMOCK_E2E_WEBHOOK_ORIGIN` с тем же origin, доступным из процесса API. Приёмником служит вторая заглушка тестового проекта. Без этой настройки тест проверяет создание, сохранение и удаление вебхука в интерфейсе.
