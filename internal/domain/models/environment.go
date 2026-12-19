package models

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func ValidProfileName(name string) bool { return profileName.MatchString(name) }

// Services maps stable configuration keys to human-readable names.
type EnvironmentRequest struct {
	Profile  string            `json:"profile"`
	Services map[string]string `json:"services"`
}

type EnvironmentProfile struct {
	Services map[string]EnvironmentService `json:"services" yaml:"services"`
}

type EnvironmentService struct {
	Project int `json:"cloud_id" yaml:"cloud_id"`
}

func (req EnvironmentRequest) ProjectNames() (map[string]string, error) {
	if !ValidProfileName(req.Profile) || len(req.Profile) > 100 || len(req.Services) == 0 || len(req.Services) > 100 {
		return nil, errors.New("expected a profile name up to 100 characters and 1 to 100 services")
	}
	names := make(map[string]string, len(req.Services))
	seen := make(map[string]bool, len(req.Services))
	for key, name := range req.Services {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(name) == "" || strings.IndexFunc(key, unicode.IsControl) >= 0 || strings.IndexFunc(name, unicode.IsControl) >= 0 || len(key) > 512 || len(name) > 512 {
			return nil, errors.New("invalid environment service key or name")
		}
		full := strings.TrimSpace(name) + " [" + req.Profile + "]"
		if seen[full] {
			return nil, errors.New("duplicate environment project name")
		}
		seen[full] = true
		names[key] = full
	}
	return names, nil
}
