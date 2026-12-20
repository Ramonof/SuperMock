package main

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"

	"SuperStub/internal/services/rest"
)

type playbackSchemaFile struct {
	hash    [sha256.Size]byte
	graphQL *rest.PlaybackGraphQL
}

func (s *playbackService) readSchema(dir string, old *playbackSnapshot) (playbackSchemaFile, error) {
	if !s.graphQL {
		return playbackSchemaFile{}, nil
	}
	file := filepath.Join(dir, "schema.graphql")
	data, err := readExchangeFile(file, documentLimit)
	if err != nil {
		if _, statErr := os.Lstat(file); os.IsNotExist(statErr) && (old == nil || old.schema.hash == [sha256.Size]byte{}) {
			return playbackSchemaFile{graphQL: &rest.PlaybackGraphQL{}}, nil
		}
		return playbackSchemaFile{}, errors.New("cannot read schema.graphql as a non-empty regular file within 2 MiB")
	}
	hash := sha256.Sum256(data)
	if old != nil && old.schema.hash == hash {
		return old.schema, nil
	}
	graph, err := rest.NewPlaybackGraphQL(data)
	if err != nil {
		return playbackSchemaFile{}, errors.New("invalid schema.graphql for GraphQL generation")
	}
	return playbackSchemaFile{hash: hash, graphQL: graph}, nil
}
