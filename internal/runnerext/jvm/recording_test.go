package jvm

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestRecordingCancellationAndLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := new(Config).Transform(ctx, nil, nil, []json.RawMessage{json.RawMessage("{}")}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var out limitedOutput
	data := make([]byte, 1<<20)
	for range 32 {
		if _, err := out.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := out.Write([]byte("x")); err == nil {
		t.Fatal("accepted oversized output")
	}
}
