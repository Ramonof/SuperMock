package rest

import (
	"math/bits"
	"sync"
	"time"

	"SuperStub/internal/domain/models"
)

// PlaybackRateLimits belongs to one logical service (including its HTTP and
// HTTPS listeners). The map is immutable once the service starts.
type PlaybackRateLimits struct {
	fallback string
	buckets  map[string]*playbackBucket
}

type playbackBucket struct {
	limit   models.RateLimit
	period  uint64 // nanoseconds per unit
	mu      sync.Mutex
	sampled time.Time
	tokens  uint64
	credit  uint64 // fractional token, in units of 1/period
}

func NewPlaybackRateLimits(settings models.RateLimits, previous *PlaybackRateLimits) (*PlaybackRateLimits, error) {
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	units := map[string]time.Duration{
		"nanoseconds": time.Nanosecond, "microseconds": time.Microsecond, "milliseconds": time.Millisecond,
		"seconds": time.Second, "minutes": time.Minute, "hours": time.Hour, "days": 24 * time.Hour,
	}
	limits := &PlaybackRateLimits{fallback: settings.Default, buckets: make(map[string]*playbackBucket, len(settings.Limits))}
	for name, limit := range settings.Limits {
		// Reloading an unrelated mapping must not grant a fresh burst.
		if previous != nil {
			if bucket := previous.buckets[name]; bucket != nil && bucket.limit == limit {
				limits.buckets[name] = bucket
				continue
			}
		}
		limits.buckets[name] = &playbackBucket{limit: limit, period: uint64(units[limit.Unit])}
	}
	return limits, nil
}

// ValidateName checks named transformers before a JVM mapping set goes live.
func (limits *PlaybackRateLimits) ValidateName(name string) error {
	if limits == nil || limits.buckets[name] == nil {
		return models.ErrUnknownRateLimit
	}
	return nil
}

// Take charges the selected mapping, using the service default for an empty
// name. Zero means allowed, otherwise the result is Retry-After in seconds.
func (limits *PlaybackRateLimits) Take(name string) (int, error) {
	if name == "" {
		if limits == nil || limits.fallback == "" {
			return 0, nil
		}
		name = limits.fallback
	}
	if err := limits.ValidateName(name); err != nil {
		return 0, err
	}
	return limits.buckets[name].take(time.Now()), nil
}

func (limits *PlaybackRateLimits) bind(stub *models.RestStub) error {
	if stub.RateLimitName != nil {
		if err := limits.ValidateName(*stub.RateLimitName); err != nil {
			return err
		}
		stub.EffectiveRateLimit = *stub.RateLimitName
	} else if limits != nil {
		stub.EffectiveRateLimit = limits.fallback
	}
	return nil
}

// Same capacity, continuous refill and whole-second Retry-After as the
// PostgreSQL take_rest_rate_limit function. Requests refused do not debit it.
func (b *playbackBucket) take(now time.Time) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	capacity := 1 + uint64(b.limit.Burst)
	available, credit := capacity, uint64(0)
	rate := uint64(b.limit.Rate)
	if !b.sampled.IsZero() {
		if now.Before(b.sampled) {
			now = b.sampled
		}
		// Keep exact fractions even at nanosecond boundaries. A long pause
		// times a high rate can exceed 64 bits before the division.
		hi, lo := bits.Mul64(uint64(now.Sub(b.sampled)), rate)
		lo, carry := bits.Add64(lo, b.credit, 0)
		hi += carry
		if hi < b.period {
			earned, remainder := bits.Div64(hi, lo, b.period)
			if earned < capacity-b.tokens {
				available, credit = b.tokens+earned, remainder
			}
		}
	}
	if available == 0 {
		perSecond := rate * uint64(time.Second)
		return int((b.period - credit + perSecond - 1) / perSecond)
	}
	b.sampled, b.tokens, b.credit = now, available-1, credit
	return 0
}
