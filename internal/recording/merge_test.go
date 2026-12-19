package recording

import (
	"encoding/json"
	"testing"
)

func TestMergePolicyAndRequestPrecision(t *testing.T) {
	first := json.RawMessage(`{"name":"a","request":{"x":9007199254740992,"y":1}}`)
	second := json.RawMessage(`{"name":"b","request":{"x":9007199254740993,"y":1}}`)
	same := json.RawMessage(`{"name":"c","request":{"y":1,"x":9007199254740992}}`)
	var b Bundle
	for _, p := range []Policy{"", "unknown", CreateScenarios} {
		if _, err := b.Merge([]json.RawMessage{first}, p, ""); err == nil || len(b.Mappings) != 0 {
			t.Fatal(p)
		}
	}
	changed, err := b.Merge([]json.RawMessage{first, second, same}, Ignore, "")
	if err != nil || len(changed) != 2 || len(b.Mappings) != 2 || string(b.Mappings[1]) != string(second) {
		t.Fatal(changed, err)
	}
}
