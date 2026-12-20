package rest

import (
	"strings"
	"testing"
)

func TestBuiltinAnthropic(t *testing.T) {
	c := newBuiltinClient(t, "anthropic")
	const path = "/v1/messages"
	const body = `{"model":"local-claude","messages":[{"role":"user","content":"hi"}],"max_tokens":128}`
	res := c.object("POST", path, body, 200)
	if res["model"] != "local-claude" || res["stop_reason"] != "end_turn" || res["role"] != "assistant" {
		t.Fatal(res)
	}
	count := c.object("POST", path+"/count_tokens", body, 200)
	if count["input_tokens"] != res["usage"].(map[string]any)["input_tokens"] {
		t.Fatal(count)
	}
	models := c.object("GET", "/v1/models", "", 200)
	if models["has_more"] != false || c.object("GET", "/v1/models/"+models["first_id"].(string), "", 200)["id"] != models["last_id"] {
		t.Fatal(models)
	}
	for _, p := range []string{path, path + "/count_tokens"} {
		if c.object("POST", p, "{}", 400)["error"].(map[string]any)["type"] != "invalid_request_error" {
			t.Fatal(p)
		}
	}
	if w := c.send("POST", path, body, map[string]string{"X-SuperMock-Status": "529"}, 529); !strings.Contains(w.Body.String(), "overloaded_error") {
		t.Fatal(w.Body.String())
	}
	events, done := c.events(path, strings.Replace(body, `"max_tokens"`, `"stream":true,"max_tokens"`, 1))
	if done || len(events) != 7 {
		t.Fatal(events)
	}
	for i, kind := range []string{"message_start", "content_block_start", "content_block_delta", "content_block_delta", "content_block_stop", "message_delta", "message_stop"} {
		if events[i]["type"] != kind {
			t.Fatal(i, events[i])
		}
	}
	first := events[0]["message"].(map[string]any)
	if first["model"] != res["model"] || first["stop_reason"] != nil {
		t.Fatal(first)
	}
	var output string
	for _, e := range events[2:4] {
		output += e["delta"].(map[string]any)["text"].(string)
	}
	if output != res["content"].([]any)[0].(map[string]any)["text"] || events[5]["delta"].(map[string]any)["stop_reason"] != "end_turn" {
		t.Fatal(output)
	}
}
