package rest

import (
	"encoding/json"
	"testing"
)

func TestBuiltinGemini(t *testing.T) {
	c := newBuiltinClient(t, "gemini")
	const base = "/v1beta/models"
	const model = base + "/gemini-2.5-flash"
	const payload = `{"contents":[{"role":"user","parts":[{"text":"Hi"}]}]}`
	if len(c.object("GET", base+"?pageSize=10", "", 200)["models"].([]any)) != 2 || c.object("GET", model, "", 200)["name"] != "models/gemini-2.5-flash" {
		t.Fatal("model discovery")
	}
	plain := c.object("POST", model+":generateContent", payload, 200)
	text := func(r map[string]any) string {
		return r["candidates"].([]any)[0].(map[string]any)["content"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"].(string)
	}
	if text(plain) != "Hello from SuperMock!" {
		t.Fatal(plain)
	}
	stream := model + ":streamGenerateContent"
	ev, done := c.events(stream+"?alt=sse&key=fake", payload)
	if done || len(ev) != 2 || text(ev[0])+text(ev[1]) != text(plain) || ev[1]["candidates"].([]any)[0].(map[string]any)["finishReason"] != "STOP" {
		t.Fatal(ev)
	}
	var batch []map[string]any
	w := c.send("POST", stream, payload, nil, 200)
	if json.Unmarshal(w.Body.Bytes(), &batch) != nil || len(batch) != 2 || text(batch[1]) != text(ev[1]) {
		t.Fatal(w.Body.String())
	}
	if c.object("POST", model+":countTokens", payload, 200)["totalTokens"] != plain["usageMetadata"].(map[string]any)["promptTokenCount"] {
		t.Fatal("token count")
	}
	vec := c.object("POST", base+"/gemini-embedding-001:embedContent", `{"content":{"parts":[{"text":"Hi"}]}}`, 200)
	if len(vec["embedding"].(map[string]any)["values"].([]any)) != 3 {
		t.Fatal(vec)
	}
	for _, action := range []string{"generateContent", "streamGenerateContent", "countTokens", "embedContent"} {
		path := model + ":" + action
		if c.object("POST", path, "{}", 400)["error"].(map[string]any)["status"] != "INVALID_ARGUMENT" {
			t.Fatal(path)
		}
		c.send("POST", path, payload, map[string]string{"X-SuperMock-Status": "429"}, 429)
	}
	c.send("POST", model+":unknown", payload, nil, 404)
}
