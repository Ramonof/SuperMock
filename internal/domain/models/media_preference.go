package models

import (
	"errors"
	"mime"
	"slices"
	"strconv"
	"strings"
)

type PreferredMedia struct {
	Available []string `json:"available"`
	Selected  string   `json:"selected"`
}

func ConcreteMediaTypes(names []string) bool {
	for _, name := range names {
		media, _, err := mime.ParseMediaType(name)
		if err != nil || !strings.Contains(media, "/") || strings.Contains(media, "*") {
			return false
		}
	}
	return true
}

func (p *PreferredMedia) Validate() error {
	if p != nil && (len(p.Available) < 2 || !slices.Contains(p.Available, p.Selected) || !ConcreteMediaTypes(p.Available)) {
		return errors.New("preferred media requires concrete response types including the selected type")
	}
	return nil
}

type mediaPreference struct {
	kind, subtype string
	params        map[string]string
	weight        float64
}

func parseMediaPreferences(header string) []mediaPreference {
	if strings.TrimSpace(header) == "" {
		header = "*/*"
	}
	var prefs []mediaPreference
	// A quoted media parameter can itself contain a comma.
	start, quoted, escaped := 0, false, false
	for i := 0; i <= len(header); i++ {
		if i < len(header) {
			ch := header[i]
			if escaped {
				escaped = false
			} else if quoted && ch == '\\' {
				escaped = true
			} else if ch == '"' {
				quoted = !quoted
			}
			if ch != ',' || quoted {
				continue
			}
		}
		media, params, err := mime.ParseMediaType(strings.TrimSpace(header[start:i]))
		start = i + 1
		kind, subtype, ok := strings.Cut(media, "/")
		if err != nil || !ok {
			continue
		}
		weight := 1.0
		if q, present := params["q"]; present {
			weight, err = strconv.ParseFloat(q, 64)
			delete(params, "q")
			if err != nil || !(weight >= 0 && weight <= 1) {
				continue
			}
		}
		prefs = append(prefs, mediaPreference{kind, subtype, params, weight})
	}
	return prefs
}

func SelectPreferredMedia(available []string, accept string) string {
	prefs := parseMediaPreferences(accept)
	maxWeight := 0.0
	selected := ""
	for _, name := range available {
		media, params, err := mime.ParseMediaType(name)
		kind, subtype, ok := strings.Cut(media, "/")
		if err != nil || !ok || strings.Contains(media, "*") {
			continue
		}
		best := -1
		weight := 0.0
		for _, p := range prefs {
			if (p.kind != "*" && p.kind != kind) || (p.subtype != "*" && p.subtype != subtype) {
				continue
			}
			match := true
			for k, v := range p.params {
				if actual, ok := params[k]; !ok || !strings.EqualFold(actual, v) {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			score := len(p.params)
			if p.kind != "*" {
				score += 1 << 16
			}
			if p.subtype != "*" {
				score += 1 << 16
			}
			if score > best || (score == best && p.weight > weight) {
				best, weight = score, p.weight
			}
		}
		if weight > maxWeight {
			selected, maxWeight = name, weight
		}
	}
	return selected
}
