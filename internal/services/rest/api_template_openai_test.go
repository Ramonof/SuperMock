package rest

import (
	"encoding/json"
	"testing"
)

func TestBuiltinOpenAI(t *testing.T) {
	c := newBuiltinClient(t, "openai")
	models := c.object("GET", "/v1/models", "", 200)
	if len(models["data"].([]any)) != 2 || c.object("GET", "/v1/models/custom-model", "", 200)["id"] != "custom-model" {
		t.Fatal(models)
	}
	for _, tc := range []struct{ path, key, kind string }{
		{"/v1/responses", "input", "response"}, {"/v1/chat/completions", "messages", "chat.completion"}, {"/v1/embeddings", "input", "list"},
	} {
		input := "Hi"
		var data any = input
		if tc.key == "messages" {
			data = []any{map[string]string{"role": "user", "content": input}}
		}
		model := "demo \"team\"\n🐱"
		payload, _ := json.Marshal(map[string]any{"model": model, tc.key: data, "stream": false})
		res := c.object("POST", tc.path, string(payload), 200)
		if res["object"] != tc.kind || res["model"] != model {
			t.Fatal(res)
		}
		if tc.kind == "list" && len(res["data"].([]any)[0].(map[string]any)["embedding"].([]any)) != 3 {
			t.Fatal(res)
		}
		if c.object("POST", tc.path, "{}", 400)["error"].(map[string]any)["param"] != tc.key {
			t.Fatal(tc)
		}
		limited := c.send("POST", tc.path, string(payload), map[string]string{"X-SuperMock-Status": "429"}, 429)
		if !json.Valid(limited.Body.Bytes()) {
			t.Fatal(limited.Body.String())
		}
	}
}

func TestBuiltinOpenAIStreams(t *testing.T) {
	c := newBuiltinClient(t, "openai")
	chat, done := c.events("/v1/chat/completions", `{"messages":[{"role":"user","content":"Hi"}],"stream":true}`)
	if !done || len(chat) != 4 {
		t.Fatal(chat)
	}
	var text string
	for _, ev := range chat {
		choice := ev["choices"].([]any)[0].(map[string]any)
		if s, ok := choice["delta"].(map[string]any)["content"].(string); ok {
			text += s
		}
	}
	if text != "Hello from SuperMock!" {
		t.Fatal(text)
	}
	events, done := c.events("/v1/responses", `{"input":"Hi","model":"foo","stream":true}`)
	if done || len(events) != 9 || events[0]["type"] != "response.created" || events[8]["type"] != "response.completed" {
		t.Fatal(events)
	}
	var combined string
	for i, ev := range events {
		if ev["sequence_number"] != float64(i) {
			t.Fatal(ev)
		}
		if d, ok := ev["delta"].(string); ok {
			combined += d
		}
	}
	if combined != text || events[8]["response"].(map[string]any)["model"] != "foo" {
		t.Fatal(events)
	}
}
