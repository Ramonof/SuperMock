package rest

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestPlaybackRateLimitRefill(t *testing.T) {
	start := time.Unix(100, 0)
	for unit, period := range map[string]time.Duration{
		"nanoseconds": time.Nanosecond, "microseconds": time.Microsecond, "milliseconds": time.Millisecond,
		"seconds": time.Second, "minutes": time.Minute, "hours": time.Hour, "days": 24 * time.Hour,
	} {
		limits, err := NewPlaybackRateLimits(models.RateLimits{Limits: map[string]models.RateLimit{"a": {Rate: 1, Unit: unit, Burst: 1}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		b := limits.buckets["a"]
		for i, step := range []struct {
			offset time.Duration
			retry  int
		}{
			{0, 0}, {0, 0}, {-period, max(1, int(period.Seconds()))},
			{period - time.Nanosecond, 1}, {period, 0}, {period, max(1, int(period.Seconds()))},
			{period * 10, 0}, {period * 10, 0}, {period * 10, max(1, int(period.Seconds()))},
		} {
			if got := b.take(start.Add(step.offset)); got != step.retry {
				t.Errorf("%s step %d: expected %d, got %d", unit, i, step.retry, got)
			}
		}
	}
}

func TestPlaybackRateLimitScenario(t *testing.T) {
	data := []byte(`{"mappings":[
        {"request":{"urlPath":"/use"},"response":{"status":200}},
        {"scenarioName":"Cart","requiredScenarioState":"Started","newScenarioState":"Full",
        "request":{"method":"POST","urlPath":"/basket","bodyPatterns":[{"equalTo":"tea"}]},"response":{"status":201}},
        {"scenarioName":"Cart","requiredScenarioState":"Started","request":{"urlPath":"/state"},
        "response":{"body":"empty","transformers":["rate-limit"],"transformerParameters":{"rateLimitName":"read"}}},
        {"scenarioName":"Cart","requiredScenarioState":"Full","request":{"urlPath":"/state"},
        "response":{"body":"full","transformers":["rate-limit"],"transformerParameters":{"rateLimitName":"read"}}}
    ]}`)
	limits, err := NewPlaybackRateLimits(models.RateLimits{Default: "write", Limits: map[string]models.RateLimit{
		"write": {Rate: 2, Unit: "minutes"}, "read": {Rate: 1, Unit: "minutes"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewPlaybackWithOptions(data, PlaybackOptions{RateLimits: limits})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/use", "", 200}, {"/basket", "coffee", 404}, {"/basket", "tea", 429}, {"/state", "", 200},
	} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if out.Code != tc.code || tc.code == 429 && out.Header().Get("Retry-After") != "30" || tc.path == "/state" && out.Body.String() != "empty" {
			t.Fatal(tc, out.Code, out.Body, out.Header())
		}
	}
}

func TestPlaybackRateLimitConcurrentReload(t *testing.T) {
	settings := models.RateLimits{Default: "shared", Limits: map[string]models.RateLimit{"shared": {Rate: 1, Unit: "hours", Burst: 4}}}
	first, err := NewPlaybackRateLimits(settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewPlaybackRateLimits(settings, first)
	if err != nil {
		t.Fatal(err)
	}
	const doc = `{"mappings":[{"request":{"urlPath":"/a"},"response":{"status":204}}]}`
	start := make(chan struct{})
	codes := make(chan int, 48)
	var wg sync.WaitGroup
	for _, limits := range []*PlaybackRateLimits{first, second} {
		h, err := NewPlaybackWithOptions([]byte(doc), PlaybackOptions{RateLimits: limits})
		if err != nil {
			t.Fatal(err)
		}
		for range 24 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				out := httptest.NewRecorder()
				h.ServeHTTP(out, httptest.NewRequest("GET", "/a", nil))
				if out.Code == 429 {
					if n, err := strconv.Atoi(out.Header().Get("Retry-After")); err != nil || n <= 0 || n > 3600 {
						t.Error(out.Header())
					}
				}
				codes <- out.Code
			}()
		}
	}
	close(start)
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if counts[204] != 5 || counts[429] != 43 {
		t.Fatal(counts)
	}
}

func TestPlaybackRateLimitFractionAndOverflow(t *testing.T) {
	start := time.Unix(100, 0)
	b := playbackBucket{limit: models.RateLimit{Rate: 3, Burst: 1}, period: uint64(time.Second)}
	// The fractional token gained between the first two requests must carry over.
	for i, step := range []struct {
		after time.Duration
		want  int
	}{
		{0, 0}, {100 * time.Millisecond, 0}, {333333333, 1}, {333333334, 0}, {666666666, 1}, {666666667, 0},
	} {
		if got := b.take(start.Add(step.after)); got != step.want {
			t.Error(i, got)
		}
	}
	high := playbackBucket{limit: models.RateLimit{Rate: 2147483647, Burst: 1}, period: 1}
	if high.take(start) != 0 || high.take(start.Add(24*time.Hour)) != 0 || high.take(start.Add(24*time.Hour)) != 0 || high.take(start.Add(24*time.Hour)) != 1 {
		t.Fatal("long refill did not saturate at capacity")
	}
}
