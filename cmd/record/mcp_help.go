package main

import (
	"context"
	"errors"
)

type helpQuery struct {
	Document string `json:"document" jsonschema:"stub_creation, stateful_stubbing, api_crawling, data_driven_stubbing or validating_and_fixing"`
}

type helpArticle struct {
	Title    string   `json:"title"`
	Text     string   `json:"content"`
	Mappings []string `json:"mappings,omitempty"`
}

// Keep examples in the binary. A document name is never a path or remote URL.
var mcpArticles = map[string]helpArticle{
	"stub_creation": {
		Title:    "Первая REST-заглушка",
		Text:     `Найдите проект через search_my_mock_apis и возьмите его строковый id. Проверьте существующие маршруты через search_stub_mappings с полями mockApiId, method и url. Передайте строку из mappings в import_stubs_to_mock_api как stubsJson вместе с mockApiId. Вызовите GET /projects/{id}/orders/42. Ожидайте статус 200 и тело ready. Для изменения используйте update_stub_mapping со stubId и полным описанием stubJson.`,
		Mappings: []string{`{"name":"Order 42","request":{"method":"GET","urlPath":"/orders/42"},"response":{"status":200,"body":"ready"}}`},
	},
	"stateful_stubbing": {
		Title:    "Сценарий с двумя состояниями",
		Text:     `Импортируйте обе строки mappings одним массивом JSON через stubsJson. Первый GET /projects/{id}/job вернёт 202 и переведёт сценарий Job из Started в Complete. Следующий GET вернёт 200. Для повтора reset_state сбрасывает все сценарии и динамическое состояние проекта. Сначала убедитесь, что сброс не помешает другим тестам. Журнал при этом сохраняется.`,
		Mappings: []string{`{"name":"Job accepted","scenarioName":"Job","requiredScenarioState":"Started","newScenarioState":"Complete","request":{"method":"GET","urlPath":"/job"},"response":{"status":202,"body":"pending"}}`, `{"name":"Job completed","scenarioName":"Job","requiredScenarioState":"Complete","request":{"method":"GET","urlPath":"/job"},"response":{"status":200,"body":"done"}}`},
	},
	"api_crawling": {
		Title: "Запись обращений к тестовому API",
		Text:  `Для собственного тестового сервиса на порту 9000 запустите supermock --target http://127.0.0.1:9000 --port 8000 --out ./recordings. Направьте разрешённые тестовые запросы на http://127.0.0.1:8000, пройдите нужные варианты ответов и остановите запись через Ctrl+C. Проверьте файлы на наличие токенов и персональных данных. Выбранные описания передайте строкой JSON в import_stubs_to_mock_api. Сравните ответы заглушек с ожидаемыми на тех же тестовых данных.`,
	},
	"data_driven_stubbing": {
		Title:    "Ответ из CSV",
		Text:     `Создайте через create_data_source в том же проекте CSV с именем stock, колонками sku и qty и хотя бы одной строкой. Проверьте типы через get_data_source. Импортируйте пример из mappings через import_stubs_to_mock_api. GET /projects/{id}/stock вернёт массив строк. Тройные фигурные скобки вставляют готовый JSON. Тип INTEGER у qty сохраняет числовое значение. Для замены строк с прежними типами используйте update_data_source_data с dataSourceId и csvData.`,
		Mappings: []string{`{"name":"Stock","metadata":{"supermockDataSource":{"name":"stock"}},"request":{"method":"GET","urlPath":"/stock"},"response":{"status":200,"headers":{"Content-Type":"application/json"},"body":"{{{data.items}}}","transformers":["response-template"]}}`},
	},
	"validating_and_fixing": {
		Title: "Диагностика несовпадений",
		Text:  `Повторите проблемный запрос в тестовом проекте. Через search_request_journal задайте mockApiId, method и url. Для точного пути используйте выражение ^/orders/42$ без префикса проекта. Сопоставьте результат с search_stub_mappings. Проверьте заголовки, тело, состояние сценария и наличие строк источника. Для фильтров по телу, заголовкам и IP-адресу (clientIpPattern) нужна предварительная запись этих полей. Проверьте get_mock_api_settings с settingsType openapi. При изменении настроек укажите актуальную revision. После исправления повторите запрос и сравните статус и тело ответа.`,
	},
}

func (t *mcpTools) documentation() {
	registerTool(t, "look_up_documentation", "Look up a bundled SuperMock guide and tested WireMock mapping examples. No file or network access.", readTool, func(_ context.Context, in helpQuery) (any, error) {
		article, ok := mcpArticles[in.Document]
		if !ok {
			return nil, errors.New("unknown documentation article")
		}
		return article, nil
	})
}
