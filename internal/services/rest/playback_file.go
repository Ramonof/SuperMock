package rest

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

// PlaybackFileTemplate holds the immutable whitelist for one mapping.
// The request is never used to open a filesystem path.
type PlaybackFileTemplate struct {
	Files   map[string][]byte `json:"files"`
	Literal bool              `json:"disableBodyFileTemplating,omitempty"`
}

func (f PlaybackFileTemplate) validate(stub models.RestStub) error {
	if stub.Type != "template" || len(f.Files) == 0 {
		return errors.New("expected a templated file response")
	}
	if f.Literal {
		return nil
	}
	variables, err := validateStateOperations(stub.StateOperations())
	if err != nil {
		return err
	}
	for name, body := range f.Files {
		if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
			return fmt.Errorf("binary response file %q requires disableBodyFileTemplating", name)
		}
		if _, err := compileTemplate(string(body), false, variables); err != nil {
			return fmt.Errorf("response file %q: %w", name, err)
		}
	}
	return nil
}

func (f PlaybackFileTemplate) render(stub *models.RestStub, r *templateRenderer) error {
	name, err := r.render(stub.ResponseBody, 4096)
	if err != nil {
		return err
	}
	body, ok := f.Files[name]
	if !ok {
		return errors.New("unknown response file")
	}
	if !f.Literal {
		stub.ResponseBody = string(body)
		return renderTemplateResponse(stub, r)
	}
	stub.ResponseBody = ""
	if err := renderTemplateResponse(stub, r); err != nil {
		return err
	}
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		stub.Type, stub.ResponseBody = "base64", base64.StdEncoding.EncodeToString(body)
	} else {
		stub.ResponseBody = string(body)
	}
	return nil
}
