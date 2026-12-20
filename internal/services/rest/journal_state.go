package rest

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type journalStateReader interface {
	JournalStateSnapshot(context.Context, int, []string) (string, map[models.StateAddress]string, error)
}

type journalState struct {
	rules          []models.StateMatcher
	values         map[models.StateAddress]string
	defaultContext string
	template       *models.PathTemplate
	needsBody      bool
}

func (s *Rest) journalStateFilter(r *http.Request, state []models.StateMatcher, rules *models.RequestConditions) (*journalState, error) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		return nil, errors.New("invalid state project")
	}
	store, ok := s.stubProvider.(journalStateReader)
	if !ok {
		return nil, errors.New("state storage unavailable")
	}
	keys := make([]string, len(state))
	for i, rule := range state {
		keys[i] = rule.Key
	}
	expression, values, err := store.JournalStateSnapshot(r.Context(), project, keys)
	if err != nil {
		return nil, errors.New("cannot load journal state or snapshot exceeds limits")
	}
	m := &journalState{rules: state, values: values, defaultContext: expression}
	if rules != nil && rules.URL != nil {
		m.template = rules.URL.PathTemplate
	}
	for _, rule := range state {
		source := rule.Context
		if source == "" {
			source = expression
		}
		if strings.Contains(source, "{{") {
			m.needsBody = true
		}
	}
	return m, nil
}

func (m *journalState) NeedsRequestBody() bool { return m.needsBody }

var errUncapturedStateBody = errors.New("request body was not recorded")

func (m *journalState) MatchRecord(ctx context.Context, entry models.RestRequestLog) (bool, error) {
	missing := false
	meta := journalMetadata(entry, m.template)
	meta.missingCapture = &missing
	renderer := templateRenderer{request: meta, plainText: true, readBody: func() ([]byte, error) {
		if entry.BinaryBody != nil {
			return *entry.BinaryBody, nil
		}
		if entry.RequestBody != nil {
			return []byte(*entry.RequestBody), nil
		}
		return nil, errUncapturedStateBody
	}}
	renderer.setDefaultContext(func() (string, error) { return m.defaultContext, nil })
	for _, rule := range m.rules {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		var name string
		var err error
		if rule.Context == "" {
			name, err = renderer.defaultStateContext()
		} else {
			name, err = renderer.render(rule.Context, 1024)
		}
		if missing || errors.Is(err, errUncapturedStateBody) || errors.Is(err, errEmptyStateContext) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if name == "" && rule.Context != "" || !validStateText(name) {
			return false, nil
		}
		value, present := m.values[models.StateAddress{Context: name, Key: rule.Key}]
		if !rule.Matches(value, present) {
			return false, nil
		}
	}
	return true, nil
}
