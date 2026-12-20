package main

import (
	"crypto/sha256"
	"errors"
	"path/filepath"

	"SuperStub/internal/services/rest"
)

type playbackContractFile struct {
	hash      [sha256.Size]byte
	validator *rest.PlaybackOpenAPI
}

func (s *playbackService) readContract(dir string, old *playbackSnapshot) (playbackContractFile, error) {
	if s.validationMode == "" || s.validationMode == "none" {
		return playbackContractFile{}, nil
	}
	data, err := readExchangeFile(filepath.Join(dir, "openapi.yaml"), documentLimit)
	if err != nil {
		return playbackContractFile{}, errors.New("OpenAPI validation requires a regular openapi.yaml file within 2 MiB")
	}
	hash := sha256.Sum256(data)
	if old != nil && old.contract.hash == hash {
		return old.contract, nil
	}
	validator, err := rest.NewPlaybackOpenAPI(data, s.validationMode, func(direction string) {
		if s.logger != nil {
			s.logger.Printf("Warning: service %q: OpenAPI %s validation failed", s.name, direction)
		}
	})
	if err != nil {
		return playbackContractFile{}, errors.New("invalid openapi.yaml for request and response validation")
	}
	return playbackContractFile{hash: hash, validator: validator}, nil
}
