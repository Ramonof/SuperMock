package models

import (
	"errors"
	"fmt"
	"strings"
)

type RateLimit struct {
	Rate  int32  `json:"rate"`
	Unit  string `json:"unit"`
	Burst int32  `json:"burst,omitempty"`
}

type RateLimits struct {
	Limits  map[string]RateLimit `json:"rateLimits"`
	Default string               `json:"default,omitempty"`
}

type NamedRateLimit struct {
	ID string `json:"id"`
	RateLimit
}

func ValidRateLimitName(name string) bool {
	return strings.TrimSpace(name) == name && name != "" && len(name) <= 200 && !strings.ContainsRune(name, 0)
}

func (s RateLimits) Validate() error {
	if s.Limits == nil {
		return errors.New("rateLimits must be an object")
	}
	if _, ok := s.Limits[s.Default]; s.Default != "" && !ok {
		return errors.New("default must name a configured rate limit")
	}
	for name, limit := range s.Limits {
		if err := (NamedRateLimit{name, limit}).Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (l NamedRateLimit) Validate() error {
	if !ValidRateLimitName(l.ID) || l.Rate < 1 || l.Burst < 0 {
		return fmt.Errorf("invalid name, rate or burst for rate limit %q", l.ID)
	}
	switch l.Unit {
	case "nanoseconds", "microseconds", "milliseconds", "seconds", "minutes", "hours", "days":
		return nil
	default:
		return fmt.Errorf("unsupported rate limit unit %q", l.Unit)
	}
}

type RateLimitExceeded struct{ RetryAfter int }

func (*RateLimitExceeded) Error() string { return "rate limit exceeded" }

var ErrUnknownRateLimit = errors.New("rate limit is not configured for this project")
