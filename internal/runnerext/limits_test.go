package runnerext

import (
	"bufio"
	"context"
	"errors"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
)

func TestRateLimitAdmissionProtocol(t *testing.T) {
	const replies = `#["shared"]
{"status":200}
!""
{"status":201}
#["shared"]
{"error":"IllegalArgumentException"}
!"shared"
{"status":429}
!"missing"
{"error":"IllegalStateException"}
#[]
{"status":200}
`
	input := new(loaderInput)
	e := &Engine{gate: make(chan struct{}, 1), input: input, output: bufio.NewScanner(strings.NewReader(replies))}
	limits, err := rest.NewPlaybackRateLimits(models.RateLimits{Default: "shared", Limits: map[string]models.RateLimit{"shared": {Rate: 1, Unit: "days"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bundle := []byte(`{"mappings":[]}`)
	if err = e.LoadSnapshot(ctx, bundle, SnapshotOptions{PlaybackOptions: rest.PlaybackOptions{RateLimits: limits}}); err != nil {
		t.Fatal(err)
	}
	request := func(want string, fail bool) {
		t.Helper()
		input.Reset()
		_, err := e.send(ctx, 'R', []byte("{}"), nil)
		if (err != nil) != fail || input.String() != "R{}\n"+want+"\n" {
			t.Fatal(input.String(), err)
		}
	}
	if input.String() != "L[]\nenabled\n" {
		t.Fatal(input.String())
	}
	request("0", false)
	if err = e.Load(ctx, bundle); !errors.Is(err, models.ErrUnknownRateLimit) || !strings.HasSuffix(input.String(), "invalid\n") {
		t.Fatal(input.String(), err)
	}
	request("86400", false)
	request("-1", true)
	if err = e.Load(ctx, bundle); err != nil || e.limits != nil || !strings.HasSuffix(input.String(), "off\n") {
		t.Fatal(input.String(), err)
	}
}
