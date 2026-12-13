package models

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
)

const MaxResponseDelayMS = 60000

type DelayDistribution struct {
	Milliseconds *int     `json:"milliseconds,omitempty"`
	Type         string   `json:"type"`
	Lower        *int     `json:"lower,omitempty"`
	Upper        *int     `json:"upper,omitempty"`
	Median       *float64 `json:"median,omitempty"`
	Sigma        *float64 `json:"sigma,omitempty"`
	MaxValue     *int     `json:"maxValue,omitempty"`
}

func (d *DelayDistribution) Validate() error {
	if d == nil {
		return nil
	}
	if d.Type != "fixed" && d.Milliseconds != nil {
		return errors.New("milliseconds is only valid for a fixed delay")
	}
	switch d.Type {
	case "fixed", "none":
		if d.Lower != nil || d.Upper != nil || d.Median != nil || d.Sigma != nil || d.MaxValue != nil {
			return errors.New("unexpected random distribution parameters")
		}
		if d.Type == "fixed" && (d.Milliseconds == nil || *d.Milliseconds < 0 || *d.Milliseconds > MaxResponseDelayMS) {
			return errors.New("fixed delay requires milliseconds between 0 and 60000")
		}
	case "uniform":
		if d.Lower == nil || d.Upper == nil || *d.Lower < 0 || *d.Lower > *d.Upper || *d.Upper > MaxResponseDelayMS || d.Median != nil || d.Sigma != nil || d.MaxValue != nil {
			return errors.New("uniform delay requires 0 <= lower <= upper <= 60000 ms")
		}
	case "lognormal":
		if d.Median == nil || d.Sigma == nil || !(*d.Median > 0 && *d.Median <= MaxResponseDelayMS) || !(*d.Sigma > 0) || math.IsInf(*d.Sigma, 0) || d.Lower != nil || d.Upper != nil {
			return errors.New("lognormal delay requires a positive median up to 60000 ms and a positive finite sigma")
		}
		if d.MaxValue != nil && (*d.MaxValue > MaxResponseDelayMS || float64(*d.MaxValue) < *d.Median) {
			return errors.New("maxValue must be between median and 60000 ms")
		}
	default:
		return errors.New("unknown delay distribution")
	}
	return nil
}

func (d *DelayDistribution) UnmarshalJSON(data []byte) error {
	type fields DelayDistribution
	var f fields
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return err
	}
	value := DelayDistribution(f)
	if err := value.Validate(); err != nil {
		return err
	}
	*d = value
	return nil
}

func (d DelayDistribution) Value() (driver.Value, error) {
	b, err := json.Marshal(d)
	return string(b), err
}

func (d *DelayDistribution) Scan(value any) error {
	switch data := value.(type) {
	case []byte:
		return json.Unmarshal(data, d)
	case string:
		return json.Unmarshal([]byte(data), d)
	default:
		return fmt.Errorf("unexpected delay distribution type %T", value)
	}
}

func (s RestStub) ResponseDelayMilliseconds() int {
	return s.EffectiveDelayMilliseconds(nil)
}

func (s RestStub) EffectiveDelayMilliseconds(project *DelayDistribution) int {
	distribution := s.DelayDistribution
	if distribution == nil {
		distribution = project
	}
	if distribution == nil {
		return s.ResponseDelayMs
	}
	return s.ResponseDelayMs + distribution.SampleMilliseconds()
}

func (d *DelayDistribution) SampleMilliseconds() int {
	if d == nil {
		return 0
	}
	return d.sample(rand.IntN, rand.NormFloat64)
}

func (d *DelayDistribution) sample(intN func(int) int, normal func() float64) int {
	if d.Type == "none" {
		return 0
	}
	if d.Type == "fixed" {
		return *d.Milliseconds
	}
	if d.Type == "uniform" {
		return *d.Lower + intN(*d.Upper-*d.Lower+1)
	}
	maximum := MaxResponseDelayMS
	if d.MaxValue != nil {
		maximum = *d.MaxValue
	}
	for {
		value := *d.Median * math.Exp(*d.Sigma*normal())
		if value <= float64(maximum) {
			return int(math.Round(value))
		}
	}
}
