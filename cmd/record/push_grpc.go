package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/services/rest"
)

const grpcVersionName = "grpc-stubs.version.json"

type grpcUpload struct {
	key, dir string
	bundle   models.WireGRPC
}

func readLocalUpload(dir, key, kind string, allowEmpty bool) (mappingUpload, int, error) {
	u := mappingUpload{key: key, dir: dir}
	if strings.EqualFold(kind, "grpc") {
		desc, err := readSyncFile(filepath.Join(dir, "grpc.dsc"), grpcschema.MaxBytes)
		if err != nil {
			return u, 0, err
		}
		raw, err := readSyncFile(filepath.Join(dir, "grpc-stubs.json"), bundleLimit)
		if err != nil {
			return u, 0, err
		}
		rpc := &grpcUpload{key: key, dir: dir, bundle: models.WireGRPC{Descriptor: desc}}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&rpc.bundle.Stubs) != nil || decoder.Decode(new(any)) != io.EOF {
			return u, 0, errors.New("invalid grpc-stubs.json")
		}
		if err := grpcschema.ValidatePublication(&rpc.bundle, rest.ValidateMessageTemplate); err != nil {
			return u, 0, err
		}
		if len(rpc.bundle.Stubs) == 0 && !allowEmpty {
			return u, 0, errors.New("empty gRPC stubs would clear the project; use --allow-empty to confirm")
		}
		u.rpc = rpc
		u.grpcOnly = true
		return u, len(desc) + len(raw), nil
	}
	body, err := readPublishedBundle(dir, allowEmpty)
	if err != nil {
		return u, 0, err
	}
	docs, err := localDocuments(dir, kind)
	if err != nil {
		return u, 0, err
	}
	size := len(body)
	for _, doc := range docs {
		size += len(doc.body)
	}
	u.body, u.documents = body, docs
	return u, size, nil
}

func (u mappingUpload) versionName() string {
	if u.grpcOnly {
		return grpcVersionName
	}
	return mappingVersionName
}

func (u mappingUpload) mediaType() string {
	if u.rpc != nil {
		return models.WireProjectMediaType
	}
	return "application/json"
}

// A project pulled by ID may yield one HTTP service and one gRPC service.
// Join the pair into one transaction, regardless of CLI argument order.
func pairUploads(uploads []mappingUpload) ([]mappingUpload, error) {
	byID := map[int]int{}
	var result []mappingUpload
	for _, u := range uploads {
		if u.project != 0 {
			if i, ok := byID[u.project]; ok {
				previous := result[i]
				if previous.grpcOnly == u.grpcOnly || previous.rpc != nil && !previous.grpcOnly {
					return nil, fmt.Errorf("service %q duplicates a destination protocol in project %d", u.key, u.project)
				}
				if u.grpcOnly {
					previous.rpc = u.rpc
					result[i] = previous
				} else {
					u.rpc = previous.rpc
					result[i] = u
				}
				continue
			}
			byID[u.project] = len(result)
		}
		result = append(result, u)
	}
	return result, nil
}

func (c *adminClient) prepareUpload(ctx context.Context, u *mappingUpload, overwrite bool) error {
	if err := c.attachDocuments(ctx, u, overwrite); err != nil {
		return err
	}
	if u.rpc == nil {
		return nil
	}
	if u.project != 0 {
		_, tag, err := c.downloadGRPC(ctx, fmt.Sprintf("/projects/%d", u.project), u.rpc.dir, u.project)
		if err != nil {
			return err
		}
		if !overwrite && u.rpc.bundle.IfMatch != tag {
			return fmt.Errorf("remote gRPC service %q has changed", u.rpc.key)
		}
		u.rpc.bundle.IfMatch = tag
		if u.grpcOnly {
			u.tag = tag
		}
	}
	body, err := json.Marshal(models.WireProjectUpload{HTTP: u.body, GRPC: &u.rpc.bundle})
	if err != nil {
		return err
	}
	if len(body) > 64<<20 {
		return errors.New("encoded project exceeds 64 MiB")
	}
	u.body = body
	return nil
}

func grpcVersionFile(dir, api string, project int, tag string) pullFile {
	data, _ := json.Marshal(mappingVersion{API: api, Project: project, Tag: tag})
	return pullFile{filepath.Join(dir, grpcVersionName), append(data, '\n')}
}

func (u mappingUpload) saveVersions(api string, project int, tag string) error {
	if (!u.grpcOnly && !mappingTagPattern.MatchString(tag)) || (u.rpc != nil && !mappingTagPattern.MatchString(u.rpc.bundle.SavedTag)) {
		return errors.New("missing server version; pull before pushing again")
	}
	if u.rpc != nil {
		if err := grpcVersionFile(u.rpc.dir, api, project, u.rpc.bundle.SavedTag).publish(true); err != nil {
			return err
		}
	}
	if !u.grpcOnly {
		return mappingVersionFile(u.dir, api, project, tag, u.documents).publish(true)
	}
	return nil
}
