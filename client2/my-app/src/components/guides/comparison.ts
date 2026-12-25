import { article, section, type Section } from './articles'
import type { Topic } from './catalog'

type Feature = {
  label: string
  oss: string
  cloud: string
  supermock: string
  topic: Exclude<Topic, 'comparison'>
  anchor?: string
}

export type Comparison = {
  rows: Feature[]
  sources: Record<string, string>
}

function category(id: string, title: string, intro: string, comparison: Comparison): Section {
  return { ...section(id, title, intro), comparison }
}

export const comparisonGuide = article('Справочник', 'SuperMock и WireMock',
  'Сравните WireMock OSS для Java, WireMock Cloud и SuperMock. Названия строк ведут к инструкциям SuperMock. Возможности Cloud зависят от тарифа.',

  category('workflow', 'Разработка и запуск',
    'WireMock OSS можно запустить прямо в тесте JVM. В Cloud и SuperMock команда работает с общим сервисом.', {
      rows: [
        { label: 'Запуск', topic: 'overview', anchor: 'launch', oss: 'В JVM, как отдельный JAR или в Docker', cloud: 'В облаке или в своей сети через Runner', supermock: 'Свой сервер с PostgreSQL, демо в Docker Compose' },
        { label: 'Редактор заглушек', topic: 'editor', oss: 'Java DSL, файлы JSON или Admin API', cloud: 'Веб-редактор и API', supermock: 'Веб-редактор, дерево маршрутов и API' },
        { label: 'Тесты и CI', topic: 'cli', oss: 'JUnit Jupiter и @WireMockTest', cloud: 'WireMock CLI, Runner и API', supermock: 'CLI и HTTP API отдельного сервера' },
        { label: 'Помощь ИИ', topic: 'tools', anchor: 'assistant', oss: 'Внешние инструменты для файлов правил', cloud: 'Подключение ИИ-агента через MCP', supermock: 'AI assistant создаёт черновик через настроенного провайдера' },
      ],
      sources: {
        'JUnit Jupiter': 'https://wiremock.org/docs/junit-jupiter/',
        'Интерфейс Cloud': 'https://docs.wiremock.io/web-ui',
        'ИИ и MCP': 'https://docs.wiremock.io/ai-mcp/ai-101',
      },
    }),

  category('requests', 'Запросы и ответы',
    'Все три продукта проверяют содержимое запроса. При переносе особенно важны синтаксис шаблонов и область действия задержек и сбоев.', {
      rows: [
        { label: 'Условия запроса', topic: 'matching', oss: 'URL, заголовки, JSONPath и XPath', cloud: 'Условия в форме или через API', supermock: 'Поля формы и JSON в Request conditions' },
        { label: 'Шаблоны ответа', topic: 'response', oss: 'Handlebars и расширения Java', cloud: 'Handlebars, данные запроса и состояние', supermock: 'Тип template, данные запроса, состояния и источников' },
        { label: 'Вебхуки', topic: 'webhooks', oss: 'HTTP-вызов из правила заглушки', cloud: 'Асинхронные HTTP-вызовы из заглушки', supermock: 'Шаблоны URL, заголовков и тела, журнал доставки' },
        { label: 'Задержки', topic: 'delay', oss: 'Фиксированные и случайные, в том числе глобальные', cloud: 'Для заглушки или всего API', supermock: 'Для ответа или проекта' },
        { label: 'Имитация сбоев', topic: 'chaos', oss: 'Ошибки соединения и повреждённые ответы в правилах', cloud: 'Chaos для доли трафика API', supermock: 'Ошибки в заглушке и Chaos для доли запросов проекта' },
      ],
      sources: {
        'Условия OSS': 'https://wiremock.org/docs/request-matching/',
        'Сбои OSS': 'https://wiremock.org/docs/simulating-faults/',
        'Возможности Cloud': 'https://docs.wiremock.io/concepts/comparison',
      },
    }),

  category('state', 'Состояние и данные',
    'Для общего этапа оплаты достаточно сценария. Для независимых заказов с одинаковым номером каждому клиенту нужен свой контекст.', {
      rows: [
        { label: 'Сценарии', topic: 'scenarios', oss: 'Именованные этапы, начало в Started', cloud: 'Переходы и сброс сценариев API', supermock: 'Переходы, просмотр и смена этапа в Scenarios' },
        { label: 'Состояние по ключу', topic: 'variables', anchor: 'sessions', oss: 'Отдельное расширение State со своим форматом', cloud: 'Ключ и контекст, в том числе из запроса', supermock: 'Проект, контекст и ключ. Сессии можно разделить по заголовку' },
        { label: 'Хранение значений', topic: 'variables', anchor: 'lifecycle', oss: 'Зависит от хранилища расширения', cloud: 'LRU-кеш без гарантии срока хранения', supermock: 'PostgreSQL. Значения сохраняются при перезапуске с той же базой' },
        { label: 'Тестовые данные', topic: 'data', oss: 'Файлы ответов и подключаемые расширения', cloud: 'Источники CSV и базы данных', supermock: 'CSV и SQL-запросы, отбор строк для заглушки' },
      ],
      sources: {
        'Сценарии OSS': 'https://wiremock.org/docs/stateful-behaviour/',
        'Расширение State': 'https://wiremock.github.io/components-site/state/',
        'Состояние Cloud': 'https://docs.wiremock.io/dynamic-state/overview',
      },
    }),

  category('traffic', 'Трафик и диагностика',
    'Журнал помогает выяснить, какое правило ответило. Запись трафика решает другую задачу — создаёт заглушки по реальным вызовам.', {
      rows: [
        { label: 'Журнал запросов', topic: 'log', oss: 'В памяти сервера, доступ через Java и Admin API', cloud: 'Журнал API в браузере и поиск близких совпадений', supermock: 'Журнал проекта в PostgreSQL, фильтры и настройка записи полей' },
        { label: 'Проверка вызовов', topic: 'log', anchor: 'count', oss: 'verify и подсчёт через API', cloud: 'Поиск и подсчёт по условиям через API', supermock: 'Count matches в HTTP history и проверка через API' },
        { label: 'Прокси', topic: 'recording', anchor: 'replay', oss: 'Переадресация по правилам прокси', cloud: 'Прокси с шаблоном адреса назначения', supermock: 'Тип Proxy с проверкой разрешённых адресов' },
        { label: 'Запись трафика', topic: 'recording', oss: 'Запись или снимок запросов из журнала', cloud: 'Запись в редакторе или через CLI', supermock: 'Record traffic с выбором полей и выгрузкой правил' },
      ],
      sources: {
        'Журнал OSS': 'https://wiremock.org/docs/verifying/',
        'Запись OSS': 'https://wiremock.org/docs/record-playback/',
        'Журнал Cloud': 'https://docs.wiremock.io/request-log',
      },
    }),

  category('contracts', 'Контракты и протоколы',
    'Импорт OpenAPI создаёт заглушки. Проверка по контракту отдельно показывает, где реальные запросы и ответы расходятся со схемой.', {
      rows: [
        { label: 'Импорт OpenAPI', topic: 'tools', anchor: 'choose', oss: 'Преобразование спецификации во внешнем инструменте', cloud: 'Генерация заглушек из спецификации', supermock: 'Импорт и экспорт OpenAPI, создание правил из дерева' },
        { label: 'Проверка контракта', topic: 'contract', anchor: 'validate', oss: 'Внешний валидатор или расширение', cloud: 'Проверка запросов и ответов', supermock: 'Режимы Soft, Hard и hard-spec, ошибки в журнале' },
        { label: 'OpenAPI в Git', topic: 'git', oss: 'Работа с файлами через Git и CI', cloud: 'Синхронизация контракта с Git', supermock: 'Pull и Push для выбранной ветки и файла' },
        { label: 'GraphQL', topic: 'graphql', oss: 'Расширение для сопоставления запросов', cloud: 'Схема, генерация данных и проверка запросов', supermock: 'Схема SDL, условия GraphQL и журнал запросов' },
        { label: 'gRPC', topic: 'grpc', oss: 'Расширение gRPC с дескрипторами', cloud: 'Отдельный тип API для gRPC', supermock: 'Импорт дескрипторов, редактор методов и тестер' },
      ],
      sources: {
        'gRPC в OSS': 'https://wiremock.org/docs/grpc/',
        'OpenAPI в Cloud': 'https://docs.wiremock.io/web-ui',
        'GraphQL в Cloud': 'https://docs.wiremock.io/graphql/overview',
      },
    }),

  category('team', 'Совместная работа',
    'Для общего стенда проверьте, как выдать коллеге доступ, назначить постоянный адрес и вернуть предыдущую версию правил.', {
      rows: [
        { label: 'Доступ к проекту', topic: 'settings', oss: 'Доступ к серверу регулирует инфраструктура команды', cloud: 'Пользователи, команды и права на API', supermock: 'Пользователи, команды и роли в проектах' },
        { label: 'Адрес сервиса', topic: 'project', anchor: 'address', oss: 'Хост и порт запущенного экземпляра', cloud: 'Поддомен API на wiremockapi.cloud', supermock: 'Путь /projects/{id} или поддомен проекта' },
        { label: 'История версий', topic: 'history', oss: 'Версии файлов в своём репозитории', cloud: 'История и восстановление версий API', supermock: 'Просмотр изменений и восстановление версии проекта' },
        { label: 'Перенос правил', topic: 'mappings', anchor: 'export', oss: 'Файлы mappings и __files', cloud: 'Импорт и экспорт формата WireMock', supermock: 'Импорт и экспорт совместимых правил и файлов' },
      ],
      sources: {
        'Запуск OSS': 'https://wiremock.org/docs/standalone/java-jar/',
        'Права в Cloud': 'https://docs.wiremock.io/security/teams-and-collaboration',
        'Версии Cloud': 'https://docs.wiremock.io/versioning/overview',
      },
    }),

  section('migration', 'Что проверить при переносе',
    'Начните с отдельного проекта и нескольких правил. Перенесите `mappings` вместе с файлами из `__files`. SuperMock проверяет входные данные и может отклонить неподдерживаемые поля. Пользовательские расширения Java и их зависимости проверьте отдельно.',
    'Повторите успешный запрос, запрос с ошибкой и два вызова с разными сессиями. Сравните статус, заголовки и тело ответа. Импорт правил сам по себе не переносит текущие значения состояния, журнал вызовов и права пользователей.'),
)
