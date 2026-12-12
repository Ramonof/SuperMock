package rest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"SuperStub/internal/domain/models"
)

type scenarioSelector interface {
	SelectRestScenario(context.Context, int, []models.RestStub, bool) (models.RestStub, bool, error)
}

func (s *Rest) chooseCandidate(ctx context.Context, project int, candidates []models.RestStub, bodyChecked bool) (models.RestStub, bool, error) {
	if len(candidates) == 0 {
		return models.RestStub{}, false, nil
	}
	first := candidates[0]
	if first.ScenarioRule() != nil {
		store, ok := s.stubProvider.(scenarioSelector)
		if !ok {
			return first, false, errors.New("scenario storage unavailable")
		}
		return store.SelectRestScenario(ctx, project, candidates, bodyChecked)
	}
	if bodyChecked || !first.HasBodyPatterns() {
		if seq, ok := s.stubProvider.(responseSequencer); ok && first.ResponseSequence != "" && first.ResponseSequence != "[]" {
			step, err := seq.NextRestResponse(ctx, first)
			return step, true, err
		}
	}
	return first, true, nil
}

func (s *Rest) selectResponse(w http.ResponseWriter, r *http.Request, project int, candidates []models.RestStub) (models.RestStub, bool, map[int]bool, error) {
	selected, found, err := s.chooseCandidate(r.Context(), project, candidates, false)
	if err != nil || !found || !selected.HasBodyPatterns() {
		return selected, found, nil, err
	}
	// Read outside the database transaction. Another request may advance a
	// scenario meanwhile, so select again against the current states.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return selected, false, nil, errors.Join(errReadingBody, err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	input := models.NewRequestBody(body, r.Header.Get("Content-Type"))
	var rejectedBodies map[int]bool
	eligible := candidates[:0]
	for _, stub := range candidates {
		if stub.HasBodyPatterns() && !input.Matches(stub.RequestConditions) {
			if rejectedBodies == nil {
				rejectedBodies = make(map[int]bool)
			}
			rejectedBodies[stub.ID] = true
			continue
		}
		eligible = append(eligible, stub)
		if stub.ScenarioRule() == nil {
			break
		}
	}
	selected, found, err = s.chooseCandidate(r.Context(), project, eligible, true)
	return selected, found, rejectedBodies, err
}

var errReadingBody = errors.New("cannot read request body")
