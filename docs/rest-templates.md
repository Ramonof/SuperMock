# Шаблоны REST-ответов

В редакторе заглушки выберите тип тела **template**. В API ему соответствует `"type":"template"`. Выражения работают в теле и значениях ответных заголовков. Например, заголовок `X-Trace` со значением `{{request.headers.X-Trace}}` возвращает идентификатор входящего запроса. Имена заголовков задаются буквально. Лимит итоговых заголовков — 64 КиБ.

Для маршрута `/users/{id}` шаблон `{{request.method}} user={{request.path.[1]}} view={{request.query.view}}` при вызове `GET /projects/7/users/42?view=short` вернёт `GET user=42 view=short`.

| Выражение | Значение |
|---|---|
| `{{request.method}}` | HTTP-метод |
| `{{request.scheme}}`, `{{request.host}}`, `{{request.port}}` | Протокол подключения, имя хоста и порт. По умолчанию порт равен 80 для HTTP и 443 для HTTPS |
| `{{request.baseUrl}}` | Протокол и хост входящего запроса, включая нестандартный порт. Например, `https://mock.example:8443` |
| `{{request.path}}`, `{{request.url}}` | Путь внутри проекта, без query или с query соответственно |
| `{{request.path.[0]}}` | Первый сегмент пути внутри проекта |
| `{{request.query.view}}` | Первое значение параметра |
| `{{request.headers.X-Tag.[1]}}` | Второе значение заголовка |
| `{{request.cookies.sid}}` | Значение cookie |
| `{{request.body}}`, `{{request.bodyAsBase64}}` | Тело входящего запроса в виде текста или Base64 |
| `{{jsonPath request.body '$.order.id'}}` | Значение поля JSON из тела запроса |
| `{{xPath request.body '/order/@ref'}}` | Атрибут корневого XML-элемента |
| `{{soapXPath request.body '/order/id/text()'}}` | Текст элемента внутри SOAP Body |
| `{{randomValue type='UUID'}}` | Новый UUID при каждом вычислении |
| `{{randomInt lower=1 upper=7}}`, `{{randomDecimal lower=0 upper=1}}` | Случайное целое от 1 до 6 или дробное число от 0 включительно до 1 исключительно |
| `{{pickRandom 'tea' 'milk'}}`, `{{{pickRandom 1 2 3 count=2}}}` | Одно из переданных значений или JSON-массив из двух случайных позиций |
| `{{random 'Name.firstName'}}`, `{{random 'Currency.code'}}` | Тестовое имя или трёхбуквенный код валюты. Доступны ключи категорий `Name` и `Currency` |
| `{{data.items.0.title}}`, `{{data.items.1.[first name]}}` | Ячейка из выборки прикреплённой CSV-таблицы. Индекс строки начинается с нуля. Отсутствующая ячейка даёт пустую строку |
| `{{{data.items}}}` | Выбранные строки CSV как массив объектов JSON. Значения ячеек остаются строками |

В фильтре CSV доступны строковые сравнения `=`, `==`, `!=`, `<>`, `<`, `>`, `<=`, `>=`. Объединяйте сравнения с помощью `AND`, `OR`, `NOT` и скобок. Например, `(sku = '{{request.query.sku}}' OR title = '{{request.headers.X-Product}}') AND NOT status = 'retired'` находит товар по артикулу или названию и исключает снятые с продажи товары. Сначала вычисляется `NOT`, затем `AND`, затем `OR`. Отсутствующее значение запроса делает результат сравнения неопределённым. В выборку входят только строки, для которых всё условие истинно.

После условия можно добавить `ORDER BY` по одному столбцу с `ASC` или `DESC`, `LIMIT` и `OFFSET`. Сравнение и сортировка лексикографические. Имя столбца с пробелами заключайте в двойные кавычки. Справа можно указать литерал в одинарных кавычках или одно выражение метаданных запроса, например `sku = '{{request.path.[1]}}'`. Значение запроса передаётся в сравнение как строка. Строки с равным ключом сортировки сохраняют порядок CSV.

Для query, заголовков и cookie поддерживаются индексы с нуля, `.first` и `.last`. Для ключа с точкой используйте скобки, например `{{request.query.[filter.name]}}`. Отсутствующее значение даёт пустую строку.

Чтобы обработать все значения одного параметра, укажите его в цикле без индекса. Для `?tag=tea&tag=&tag=milk` шаблон `{{#each request.query.tag as |v|}}[{{v}}]{{else}}Нет меток{{/each}}` вернёт `[tea][][milk]`. Такой же цикл по `request.headers.X-Tag` или `request.cookies.sid` перебирает повторные значения в порядке получения. Запятая внутри значения заголовка сохраняется. [Пример цикла по параметрам в WireMock Cloud](https://docs.wiremock.io/response-templating/conditional-logic-and-iteration#iteration)

В `jsonPath` путь пишется в одинарных или двойных кавычках. При точном пути строка возвращается как текст, объект и массив — как JSON, а отсутствующее поле, `null` и некорректное входное тело дают пустую строку. Выборка по нескольким элементам, например `{{{jsonPath request.body '$.items[*].id'}}}`, возвращает массив JSON, включая `[]` при пустой выборке. Предел одной выборки — 4096 результатов. [Примеры JSONPath в WireMock Cloud](https://docs.wiremock.io/response-templating/json)

Двойные скобки экранируют HTML. Тройные вставляют значение без преобразования, например `{{{request.body}}}`. Для шаблонов с JSON установите соответствующий `Content-Type` и используйте сырую вставку только для уже корректного JSON. По умолчанию ответ имеет тип `text/plain; charset=utf-8`.

Чтобы вывести несколько узлов XML в порядке выборки, используйте блок `each`. Например, для запроса `<order><line ref="A">Чай</line><line ref="B">Кофе</line></order>` шаблон ниже вернёт `[A] Чай;[B] Кофе;`.

```handlebars
{{#each (xPath request.body '/order/line') as |line|}}[{{line.attributes.ref}}] {{line.text}};{{else}}Нет позиций{{/each}}
```

Внутри блока доступны имя узла `line.name`, текст `line.text`, атрибуты и сам узел `line`. Переменная `@index` отсчитывает позиции с нуля, `@first` и `@last` отмечают границы выборки. Для SOAP замените `xPath` на `soapXPath`. Вложенные блоки могут обращаться к именованным элементам внешних циклов. На один ответ вместе с заголовками допускается до 4096 итераций. [Циклы по XML в WireMock Cloud](https://docs.wiremock.io/response-templating/xml#iterating-over-xml-elements)

Через `each` можно перебрать и результат `jsonPath`. Например, для заказа с массивом `lines` этот шаблон выводит артикул и количество каждой позиции.

```handlebars
{{#each (jsonPath request.body '$.lines') as |line|}}{{line.sku}} × {{line.qty}}{{#unless @last}}, {{/unless}}{{else}}Нет позиций{{/each}}
```

Для объекта используйте `as |value key|`. Например, при `{"bins":{"west":3,"east":2}}` шаблон `{{#each (jsonPath request.body '$.bins') as |v k|}}[{{k}}={{v}}]{{/each}}` вернёт `[west=3][east=2]`. Ключи идут в порядке исходного JSON. Вложенные коллекции доступны через `{{#each line.tags}}`, ключ с точкой — через `{{line.[product.id]}}`. [Циклы по JSON в WireMock Cloud](https://docs.wiremock.io/response-templating/json#iterating-over-json-elements)

Для условного ответа используйте `if`, `else if` и `else`. Блок `unless` выполняется при ложном условии. Например, этот шаблон проверяет логическое поле JSON, затем заголовок запроса.

```handlebars
{{#if (jsonPath request.body '$.paid')}}Оплачено{{else if request.headers.X-Test}}Тестовый заказ{{else}}Ожидает оплаты{{/if}}
```

Условие различает логическое значение `false` и строку `"false"`. Пустая строка, пустой список, числовой ноль и отсутствующее поле дают ложь. Проверка `request.query.flag` определяет наличие параметра, а `request.query.flag.first` проверяет его первое значение. Для XPath достаточно одного найденного узла. Внутри цикла, например, `{{#unless @last}},{{/unless}}` ставит запятую между элементами. [Условия в WireMock Cloud](https://docs.wiremock.io/response-templating/conditional-logic-and-iteration)

Операторы `eq`, `neq`, `gt`, `gte`, `lt` и `lte` можно вывести как `true` или `false`, вложить в условие или использовать в качестве блока. Например, шаблон ниже выбирает ответ по числу из JSON и строке из query.

```handlebars
{{#gte (jsonPath request.body '$.qty') 10}}Опт{{else eq request.query.mode.first 'test'}}Тест{{else}}Розница{{/gte}}
```

Для сравнения отдельного значения query, заголовка или cookie используйте индекс или `.first`. Числа сравниваются с сохранением десятичной точности. Равенство учитывает тип, поэтому строка `"2"` отличается от числа `2`. Для сравнения по порядку нужны два числа, две строки или два логических значения. Ошибка типа в вычисляемой ветви приводит к HTTP 500. [Операторы сравнения WireMock Cloud](https://docs.wiremock.io/response-templating/conditional-logic-and-iteration#comparison-helpers)

Сервис проверяет выражения при сохранении. Действуют ограничения в 1 МиБ для тела запроса, используемого шаблоном, 4 МиБ для итогового ответа и 4096 выражений на шаблон.

Операторы `and` и `or` принимают одно или несколько условий, `not` — одно. Например, `{{#and (gte (jsonPath request.body '$.priority') 10) (not request.query.preview)}}Срочно{{else}}Обычно{{/and}}` выбирает срочный режим при приоритете от 10 и отсутствии параметра `preview`. Условия вычисляются слева направо, пока результат не определён. [Логические операторы WireMock Cloud](https://docs.wiremock.io/response-templating/conditional-logic-and-iteration#comparison-helpers)
