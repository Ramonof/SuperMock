package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Check every destination before creating the first remote project. Existing
// bindings are never changed by an explicit --to or inherited through aliases.
func (e *syncManifestEdit) checkBinding(u mappingUpload, profile bool) error {
	entry := mappingValue(e.services, u.key)
	if entry == nil || entry.Kind != yaml.MappingNode || entry.Anchor != "" || mappingValue(entry, "<<") != nil {
		return errors.New("expected an explicit service mapping")
	}
	if profile && mappingValue(entry, "out") != nil {
		return errors.New("a local output profile cannot also store a cloud_id")
	}
	if mappingValue(entry, "project") != nil || mappingValue(entry, "cloud_id") != nil {
		return errors.New("omit project and cloud_id to create an unbound service")
	}
	if u.name == "" || len(u.name) > 512 || strings.IndexFunc(u.name, unicode.IsControl) >= 0 {
		return errors.New("invalid project name")
	}
	info, err := os.Lstat(filepath.Join(u.dir, mappingVersionName))
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("invalid mapping version file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (c *adminClient) createAndLink(ctx context.Context, out io.Writer, e *syncManifestEdit, u mappingUpload) error {
	if err := e.unchanged(); err != nil {
		return err
	}
	id, tag, err := c.pushNewProject(ctx, out, u.name, u.body)
	if err != nil {
		return err
	}
	entry := mappingValue(e.services, u.key)
	entry.Content = append(entry.Content, yamlString("cloud_id"), yamlString(strconv.Itoa(id)))
	if err = e.save(); err != nil {
		// The server has committed. Give the operator enough information to
		// recover the binding without repeating the create request.
		return fmt.Errorf("project %d created; set cloud_id to %d in %s for %q before retrying: %w", id, id, e.path, u.key, err)
	}
	if !mappingTagPattern.MatchString(tag) {
		return fmt.Errorf("project %d linked without a server version; pull before pushing again", id)
	}
	if err = mappingVersionFile(u.dir, c.base, id, tag, u.documents).publish(true); err != nil {
		return fmt.Errorf("project %d linked; could not save its version: %w", id, err)
	}
	return nil
}
