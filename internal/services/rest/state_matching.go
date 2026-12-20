package rest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"

	"SuperStub/internal/domain/models"
)

type stateMatcherReader interface {
	ReadStateValues(context.Context, int, []models.StateAddress) (map[models.StateAddress]string, error)
}

func validateStateMatchers(rules []models.StateMatcher) error {
	if len(rules) > 100 {
		return errors.New("at most 100 state matchers per stub")
	}
	for _, rule := range rules {
		if rule.Key == "" || rule.Matcher == nil {
			return errors.New("a state matcher needs a key and a matcher")
		}
		if err := ValidateMessageTemplate(rule.Key); err != nil {
			return err
		}
		if err := ValidateMessageTemplate(rule.Context); err != nil {
			return err
		}
	}
	return nil
}

func (s *Rest) stateCandidateMatcher(w http.ResponseWriter, req *http.Request, project int, path, escapedPath string, guards *stateGuards) func(models.RestStub) (bool, error) {
	readDefault := s.defaultContextSource(req.Context(), project)
	meta := newRequestMetadata(req, path)
	body := sync.OnceValues(func() ([]byte, error) {
		data, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
		if err == nil {
			req.Body = io.NopCloser(bytes.NewReader(data))
		}
		return data, err
	})
	return func(stub models.RestStub) (bool, error) {
		store, ok := s.stubProvider.(stateMatcherReader)
		if !ok {
			return false, errors.New("state matching unavailable")
		}
		renderer := templateRenderer{request: meta.withStubPath(stub, escapedPath), plainText: true, readBody: body}
		renderer.setDefaultContext(readDefault)
		rules := stub.StateMatchers()
		addresses := make([]models.StateAddress, len(rules))
		for i, rule := range rules {
			var name string
			var err error
			if rule.Context != "" {
				name, err = renderer.render(rule.Context, 1024)
			} else {
				name, err = renderer.defaultStateContext()
			}
			if errors.Is(err, errEmptyStateContext) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if (name == "" && rule.Context != "") || !validStateText(name) {
				return false, nil
			}
			key, err := renderer.render(rule.Key, 1024)
			if err != nil {
				return false, err
			}
			if key == "" || !validStateText(key) {
				return false, nil
			}
			addresses[i] = models.StateAddress{Context: name, Key: key}
		}
		values, err := store.ReadStateValues(req.Context(), project, addresses)
		if err != nil {
			return false, err
		}
		for i, rule := range rules {
			value, present := values[addresses[i]]
			if !rule.Matches(value, present) {
				return false, nil
			}
		}
		if len(stub.StateOperations()) > 0 {
			guards.forStub(stub.ID).addresses = addresses
		}
		return true, nil
	}
}
