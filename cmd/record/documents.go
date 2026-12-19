package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

const documentLimit = 2 << 20

type apiDocument struct {
	path, contentType string
	graphql           bool
}

func documentCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) < 2 || args[1] != "pull" && args[1] != "push" {
		return errors.New("use open-api|graphql pull|push PROJECT [-f FILE] [--api URL]")
	}
	push := args[1] == "push"
	flags := flag.NewFlagSet(args[0]+" "+args[1], flag.ContinueOnError)
	flags.SetOutput(stderr)
	api := flags.String("api", "http://127.0.0.1:8080", "SuperMock management API")
	var file string
	flags.StringVar(&file, "file", "", "local document file (default: stdin or stdout)")
	flags.StringVar(&file, "f", "", "short form of --file")
	var overwrite, watch bool
	if push {
		flags.BoolVar(&watch, "watch", false, "publish stable file changes until interrupted")
		flags.BoolVar(&watch, "w", false, "short form of --watch")
	} else {
		flags.BoolVar(&overwrite, "overwrite", false, "replace an existing local file")
	}
	keys, err := commandOperands(flags, args[2:])
	if err != nil {
		return err
	}
	defaults := []string{"file"}
	if push {
		defaults = append(defaults, "watch")
	}
	if err := nestedDefaults(flags, args[0], args[1], defaults...); err != nil {
		return err
	}
	if watch && file == "" {
		return errors.New("--watch requires --file")
	}
	if len(keys) != 1 {
		return errors.New("expected one project number")
	}
	project, err := strconv.Atoi(keys[0])
	if err != nil || project <= 0 {
		return errors.New("expected a positive project number")
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	base := "/projects/" + strconv.Itoa(project)
	doc := apiDocument{path: base + "/openapi-contract", contentType: "application/yaml"}
	if args[0] == "graphql" {
		doc = apiDocument{path: base + "/graphql-schema", contentType: "application/graphql", graphql: true}
	}
	if !push {
		data, err := client.download(ctx, doc.path, documentLimit, true)
		if err != nil {
			return err
		}
		if data == nil {
			return errors.New("no document configured for this project")
		}
		if file != "" {
			return (pullFile{path: file, body: data}).publish(overwrite)
		}
		_, err = stdout.Write(data)
		return err
	}
	var data []byte
	if file == "" {
		data, err = io.ReadAll(io.LimitReader(stdin, documentLimit+1))
	} else {
		data, err = readSyncFile(file, documentLimit)
	}
	if err != nil {
		return err
	}
	if err := client.pushDocument(ctx, doc, data, nil); err != nil {
		return err
	}
	if watch {
		return client.watchDocument(ctx, doc, file, data, stderr)
	}
	return nil
}

func (c *adminClient) pushDocument(ctx context.Context, doc apiDocument, data, previous []byte) error {
	if len(bytes.TrimSpace(data)) == 0 || len(data) > documentLimit {
		return errors.New("expected a non-empty document of at most 2 MiB")
	}
	query, err := c.documentSettings(ctx, doc, previous)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, c.base+doc.path+"?"+query.Encode(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", doc.contentType)
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusBadRequest {
		return errDocumentRejected
	}
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("document update returned HTTP %d", response.StatusCode)
	}
	return nil
}

// A plain PUT otherwise resets validation settings and GraphQL federation.
// Use the revision read with the settings for the conditional write.
func (c *adminClient) documentSettings(ctx context.Context, doc apiDocument, previous []byte) (url.Values, error) {
	q := url.Values{}
	if doc.graphql {
		raw, err := c.download(ctx, doc.path+"?view=configuration", 14<<20, true)
		if err != nil {
			return nil, err
		}
		var settings struct {
			Federated *bool  `json:"federated"`
			Revision  string `json:"revision"`
			Document  string `json:"document"`
		}
		q.Set("revision", "0")
		if raw != nil {
			if json.Unmarshal(raw, &settings) != nil || settings.Federated == nil {
				return nil, errors.New("invalid GraphQL settings")
			}
			rev, err := strconv.ParseInt(settings.Revision, 10, 64)
			if err != nil || rev < 1 {
				return nil, errors.New("invalid GraphQL revision")
			}
			q.Set("revision", settings.Revision)
			q.Set("federation", strconv.FormatBool(*settings.Federated))
		}
		if previous != nil && settings.Document != string(previous) {
			return nil, errRemoteDocumentChanged
		}
		return q, nil
	}
	raw, err := c.download(ctx, doc.path+"?view=editor", 14<<20, false)
	if err != nil {
		return nil, err
	}
	var settings struct {
		Document          string `json:"document"`
		Enabled           *bool  `json:"enabled"`
		Mode              string `json:"mode"`
		ValidateResponses *bool  `json:"validateResponses"`
		Revision          string `json:"revision"`
	}
	if json.Unmarshal(raw, &settings) != nil || settings.Enabled == nil || settings.ValidateResponses == nil {
		return nil, errors.New("invalid OpenAPI settings")
	}
	if previous != nil && settings.Document != string(previous) {
		return nil, errRemoteDocumentChanged
	}
	rev, err := strconv.ParseInt(settings.Revision, 10, 64)
	if err != nil || rev < 0 || *settings.Enabled != (rev > 0) {
		return nil, errors.New("invalid OpenAPI revision")
	}
	q.Set("revision", settings.Revision)
	if *settings.Enabled {
		switch settings.Mode {
		case "hard", "soft", "hard-spec":
			q.Set("mode", settings.Mode)
		default:
			return nil, errors.New("invalid OpenAPI validation mode")
		}
		if *settings.ValidateResponses {
			q.Set("scope", "requests-and-responses")
		}
	}
	return q, nil
}
