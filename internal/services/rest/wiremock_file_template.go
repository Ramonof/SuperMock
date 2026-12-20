package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/responsefile"
)

const fileTemplateType = "file-template"

type storedFileTemplate struct {
	Name string `json:"bodyFileName"`
	PlaybackFileTemplate
}

func decodeStoredFile(raw string) (storedFileTemplate, error) {
	var file storedFileTemplate
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || dec.Decode(&file) != nil {
		return file, errors.New("invalid file response")
	}
	return file, nil
}

func validateStoredFile(stub models.RestStub, variables map[string]boundVariable) error {
	file, err := decodeStoredFile(stub.ResponseBody)
	if err != nil {
		return err
	}
	if err := validateHeaderTemplates(stub.ResponseHeaders, variables); err != nil {
		return err
	}
	if _, err := compileTemplate(file.Name, false, variables); err != nil {
		return err
	}
	if err := file.CheckPaths(file.Name); err != nil {
		return err
	}
	stub.Type = "template"
	return file.validate(stub)
}

// CheckPaths also guards self-contained bundles, which can arrive without
// a ZIP archive or a local __files directory.
func (f PlaybackFileTemplate) CheckPaths(name string) error {
	p, err := responsefile.Parse(name)
	if err != nil {
		return err
	}
	match, err := p.Compile()
	if err != nil {
		return err
	}
	if len(f.Files) == 0 || len(f.Files) > wireFileLimit {
		return errors.New("expected 1 to 4096 response files")
	}
	remaining := wireProjectLimit
	for path, body := range f.Files {
		if body == nil || !match.Matches(path) {
			return fmt.Errorf("invalid or unrelated response file %q", path)
		}
		remaining -= len(path) + len(body)
		if remaining < 0 {
			return &http.MaxBytesError{Limit: wireProjectLimit}
		}
	}
	return nil
}

func (p *wireTransformerParameters) disableFileTemplate() (bool, error) {
	if p == nil || p.Disable == nil {
		return false, nil
	}
	switch string(bytes.TrimSpace(p.Disable)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("disableBodyFileTemplating must be boolean")
	}
}

func (res *wireResponse) storeFiles(stub *models.RestStub) error {
	params := res.Parameters
	if params != nil && params.FileNames != nil {
		return errors.New("supermockFileNames requires a project with local files and no embedded file set")
	}
	if res.FileName == nil {
		if params != nil && (params.Files != nil || params.Disable != nil) {
			return errors.New("file parameters require bodyFileName")
		}
		return nil
	}
	if params == nil || params.Files == nil {
		return errors.New("bodyFileName requires a project containing __files")
	}
	if stub.Type == "text" && responsefile.RecordingKey(*res.FileName) != "" {
		return res.storeRecordedFile(stub)
	}
	if stub.Type != "template" || res.Body != nil || res.JSON != nil || res.Base64 != nil || res.Fault != "" {
		return errors.New("file responses require response-template and a single bodyFileName")
	}
	disable, err := params.disableFileTemplate()
	if err != nil {
		return err
	}
	file := storedFileTemplate{Name: *res.FileName, PlaybackFileTemplate: PlaybackFileTemplate{Literal: disable, Files: params.Files}}
	raw, err := json.Marshal(file)
	if err != nil {
		return err
	}
	stub.Type, stub.ResponseBody = fileTemplateType, string(raw)
	return nil
}

func (res *wireResponse) exportFiles(raw string) error {
	file, err := decodeStoredFile(raw)
	if err != nil {
		return err
	}
	res.FileName = &file.Name
	res.Transformers = []string{"response-template"}
	res.Parameters = &wireTransformerParameters{Files: file.Files}
	if file.Literal {
		res.Parameters.Disable = json.RawMessage("true")
	}
	return nil
}
