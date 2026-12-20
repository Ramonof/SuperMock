package rest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
	"SuperStub/internal/httpdelivery"
)

type scenarioSelector interface {
	SelectRestScenario(context.Context, int, []models.RestStub, bool) (models.RestStub, bool, error)
}

func (s *Rest) chooseCandidate(ctx context.Context, project int, candidates []models.RestStub, bodyChecked bool) (models.RestStub, bool, error) {
	if len(candidates) == 0 {
		return models.RestStub{}, false, nil
	}
	first := candidates[0]
	if first.ScenarioRule() == nil {
		if !bodyChecked && first.HasBodyPatterns() {
			return first, true, nil
		}
		candidates = candidates[:1]
	}
	if first.ScenarioRule() != nil || first.EffectiveRateLimit != "" || first.RateLimitName != nil {
		store, ok := s.stubProvider.(scenarioSelector)
		if !ok {
			return first, false, errors.New("transactional stub selection unavailable")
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

func (s *Rest) selectResponse(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string, candidates []models.RestStub, guards *stateGuards) (models.RestStub, bool, map[int]string, error) {
	selected, found, rejected, err := s.selectCandidate(w, r, project, path, escapedPath, candidates, guards)
	if store, ok := s.stubProvider.(*playbackStore); ok && found && err == nil && store.bodyFiles[selected.ID] {
		httpdelivery.MarkBodyFile(w)
	}
	return selected, found, rejected, err
}

func (s *Rest) selectCandidate(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string, candidates []models.RestStub, guards *stateGuards) (models.RestStub, bool, map[int]string, error) {
	selected, found, err := s.chooseCandidate(r.Context(), project, candidates, false)
	if err != nil || !found || !selected.HasBodyPatterns() {
		return selected, found, nil, err
	}
	// Read outside the database transaction. Another request may advance a
	// scenario meanwhile, so select again against the current states.
	var body []byte
	readBody := sync.OnceValues(func() ([]byte, error) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			return nil, errors.Join(errReadingBody, err)
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		return data, nil
	})
	var meta *requestMetadata
	var state *expressionState
	var input *models.RequestBody
	var operation *graphql.Request
	var parsedGraphQL bool
	var rejectedBodies map[int]string
	eligible := candidates[:0]
	for _, stub := range candidates {
		conditions := stub.RequestConditions
		hasValidBody := conditions != nil && conditions.OpenAPIValidBody != nil
		hasRequestError := conditions != nil && conditions.OpenAPIRequestError != nil
		hasGraphQL := conditions != nil && conditions.GraphQLQuery != nil
		if input == nil && (hasValidBody || hasRequestError && conditions.OpenAPIRequestError.NeedsBody() || stub.MatchesRawBody() || hasGraphQL && r.Method != http.MethodGet) {
			body, err = readBody()
			if err != nil {
				return selected, false, nil, err
			}
			input = models.NewRequestBody(body, r.Header.Get("Content-Type"))
		}
		if hasGraphQL && !parsedGraphQL {
			operation = graphql.ReadRequest(r, body)
			parsedGraphQL = true
		}
		var difference string
		switch {
		case hasGraphQL && !conditions.GraphQLQuery.Matches(operation):
			difference = "GraphQL operation"
		case stub.MatchesRawBody() && !input.Matches(conditions):
			difference = "request body"
		case hasValidBody && !conditions.OpenAPIValidBody.ValidBody(r, path, escapedPath, body):
			difference = "OpenAPI request body"
		case hasRequestError && !conditions.OpenAPIRequestError.Matches(r, path, escapedPath, body):
			difference = "OpenAPI request error"
		}
		if difference == "" && conditions != nil && conditions.Mountebank != nil {
			ok, err := conditions.Mountebank.Matches(r, path, readBody)
			if err != nil {
				return selected, false, nil, errors.Join(errReadingBody, err)
			}
			if !ok {
				difference = "Mountebank predicates"
			}
		}
		if difference == "" && conditions != nil && conditions.Expression != nil {
			if meta == nil {
				m := newRequestMetadata(r, path)
				meta = &m
			}
			renderer := templateRenderer{request: meta.withStubPath(stub, escapedPath), plainText: true, readBody: readBody}
			if state == nil {
				if store, ok := s.stubProvider.(dynamicStateStorage); ok {
					state = &expressionState{ctx: r.Context(), project: project, store: store, readDefault: s.defaultContextSource(r.Context(), project)}
				}
			}
			if state != nil {
				state.bind(&renderer, guards, stub)
			}
			output, err := renderer.render(*conditions.Expression, maxTemplateOutput)
			if state != nil && state.err != nil {
				return selected, false, nil, state.err
			}
			if errors.Is(err, errReadingBody) {
				return selected, false, nil, err
			}
			if err == nil && output != "true" && output != "false" {
				recordExpressionOutput(r, stub.ID, output)
			}
			if err != nil || output != "true" {
				difference = "request expression"
			}
		}
		if difference != "" {
			if rejectedBodies == nil {
				rejectedBodies = make(map[int]string)
			}
			rejectedBodies[stub.ID] = difference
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

func validateMatchExpression(source string) error {
	if strings.TrimSpace(source) == "" || len(source) > 64<<10 {
		return errors.New("request expression must contain 1 to 65536 bytes of template text")
	}
	if err := ValidateMessageTemplate(source); err != nil {
		return fmt.Errorf("request expression: %w", err)
	}
	return nil
}

var errReadingBody = errors.New("cannot read request body")
