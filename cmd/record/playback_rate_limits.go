package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"gopkg.in/yaml.v3"
)

type playbackLimitFile struct {
	hash   [sha256.Size]byte
	limits *rest.PlaybackRateLimits
}

func readPlaybackLimits(dir string, old playbackLimitFile) (playbackLimitFile, error) {
	name := filepath.Join(dir, "rate-limits.yaml")
	if _, err := os.Lstat(name); os.IsNotExist(err) {
		return playbackLimitFile{}, nil
	}
	data, err := readExchangeFile(name, 1<<20)
	if err != nil {
		return old, errors.New("expected rate-limits.yaml to be a nonempty regular file within 1 MiB")
	}
	hash := sha256.Sum256(data)
	if hash == old.hash {
		return old, nil
	}

	settings, err := decodePlaybackLimits(data)
	if err != nil {
		return old, err
	}
	limits, err := rest.NewPlaybackRateLimits(settings, old.limits)
	if err != nil {
		return old, err
	}
	return playbackLimitFile{hash: hash, limits: limits}, nil
}

func decodePlaybackLimits(data []byte) (models.RateLimits, error) {
	var settings models.RateLimits
	// YAML can silently truncate a float when decoding it directly into an
	// integer. Use the strict JSON field types of the settings API instead.
	var node yaml.Node
	if err := decodeRecorderYAML("rate-limits.yaml", data, &node); err != nil {
		return settings, err
	}
	var value any
	if rejectNullOverrides(&node) != nil || node.Decode(&value) != nil {
		return settings, errors.New("invalid or null value in rate-limits.yaml")
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 1<<20 {
		return settings, errors.New("invalid rate-limits.yaml document")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&settings); err != nil {
		return settings, errors.New("invalid rate-limits.yaml fields")
	}
	return settings, nil
}
