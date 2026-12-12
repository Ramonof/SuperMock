package models

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type ChaosMode string

const (
	ChaosClose   ChaosMode = "socket_close"
	ChaosReset   ChaosMode = "socket_reset"
	ChaosInvalid ChaosMode = "invalid_http"
	ChaosDelay   ChaosMode = "long_delay"
	ChaosStatus  ChaosMode = "http_error"
)

type ChaosSettings struct {
	Enabled    bool        `json:"enabled"`
	Percentage float64     `json:"percentage"`
	Modes      []ChaosMode `json:"modes"`
	DelayMs    int         `json:"delay_ms"`
	Statuses   []int       `json:"statuses"`
}

func DefaultChaosSettings() ChaosSettings {
	return ChaosSettings{Percentage: 10, Modes: []ChaosMode{ChaosClose, ChaosReset, ChaosInvalid, ChaosDelay, ChaosStatus}, DelayMs: 1000, Statuses: []int{500, 503}}
}

func (s ChaosSettings) Validate() error {
	if math.IsNaN(s.Percentage) || s.Percentage < 0 || s.Percentage > 100 {
		return errors.New("percentage must be between 0 and 100")
	}
	if s.Enabled && len(s.Modes) == 0 {
		return errors.New("enable at least one failure mode")
	}
	for i, mode := range s.Modes {
		switch mode {
		case ChaosClose, ChaosReset, ChaosInvalid, ChaosDelay, ChaosStatus:
		default:
			return fmt.Errorf("unknown chaos mode %q", mode)
		}
		if slices.Contains(s.Modes[:i], mode) {
			return fmt.Errorf("duplicate chaos mode %q", mode)
		}
	}
	if s.DelayMs < 0 || s.DelayMs > 60000 || s.DelayMs == 0 && slices.Contains(s.Modes, ChaosDelay) {
		return errors.New("delay_ms must be between 1 and 60000 when long delay is selected")
	}
	if slices.Contains(s.Modes, ChaosStatus) && len(s.Statuses) == 0 {
		return errors.New("choose at least one HTTP error status")
	}
	for i, code := range s.Statuses {
		if code < 400 || code > 599 || slices.Contains(s.Statuses[:i], code) {
			return errors.New("statuses must contain distinct HTTP error codes between 400 and 599")
		}
	}
	return nil
}
