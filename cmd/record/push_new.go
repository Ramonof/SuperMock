package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func (c *adminClient) pushNewProject(ctx context.Context, out io.Writer, u mappingUpload) (int, string, error) {
	name := strings.TrimSpace(u.name)
	resp, err := c.postAs(ctx, "/projects/from-wiremock?name="+url.QueryEscape(name), u.body, u.mediaType())
	if err != nil {
		return 0, "", fmt.Errorf("check for the new project before retrying: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return 0, "", fmt.Errorf("project creation returned HTTP %d", resp.StatusCode)
	}
	var created struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		Imported int    `json:"imported"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err != nil || len(data) > 8192 || json.Unmarshal(data, &created) != nil || created.ID <= 0 || created.Name != name || created.Imported < 0 {
		return 0, "", errors.New("invalid creation response; check for the new project before retrying")
	}
	if u.rpc != nil {
		u.rpc.bundle.SavedTag = resp.Header.Get("X-SuperMock-GRPC-Version")
		fmt.Fprintf(out, "Created project %d with %d gRPC stubs\n", created.ID, len(u.rpc.bundle.Stubs))
	} else {
		fmt.Fprintf(out, "Created project %d with %d HTTP mappings\n", created.ID, created.Imported)
	}
	return created.ID, resp.Header.Get("X-SuperMock-Mappings-Version"), nil
}
