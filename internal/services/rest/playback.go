package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"sync"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/runnerproxy"
)

// A local instance owns an immutable snapshot. Synthetic IDs have meaning
// only inside this snapshot, so two services may use the same scenario name.
type playbackStore struct {
	stubs   []models.RestStub
	sources PlaybackSources
	mu      sync.Mutex
	states  map[string]string
	dynamic playbackValues
}

// PlaybackSources resolves source keys and Cloud IDs to immutable tables.
// A source can exist but temporarily have no valid snapshot.
type PlaybackSources map[string]func() (models.CSVTable, bool)

func NewPlayback(data []byte) (http.Handler, error) {
	return NewPlaybackWithSources(data, nil, nil)
}

func NewPlaybackWithSources(data []byte, sources PlaybackSources, missing func(stub, ref string)) (http.Handler, error) {
	return NewPlaybackWithProxy(data, sources, missing, nil)
}

func NewPlaybackWithProxy(data []byte, sources PlaybackSources, missing func(stub, ref string), origins runnerproxy.Origins) (http.Handler, error) {
	return NewPlaybackWithWebhooks(data, sources, missing, origins, nil)
}

func NewPlaybackWithWebhooks(data []byte, sources PlaybackSources, missing func(stub, ref string), origins runnerproxy.Origins, hooks *PlaybackWebhooks) (http.Handler, error) {
	var bundle wireBundle
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) || decoder.Decode(&bundle) != nil || bundle.Mappings == nil {
		return nil, errors.New("expected a WireMock mappings bundle")
	}
	origins = maps.Clone(origins)
	stubs, _, err := compileWireMappings(1, bundle.Mappings)
	if err != nil {
		return nil, err
	}
	store := &playbackStore{sources: sources, stubs: stubs, states: make(map[string]string)}
	for i := range stubs {
		stub := &stubs[i]
		stub.ID = i + 1
		if err := checkProxyOrigin(*stub, origins); err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, err)
		}
		if binding := stub.CSVBinding(); binding != nil && missing != nil && (sources[binding.Name] == nil || binding.SourceProjectID != 0 || binding.Kind == "database") {
			missing(stub.Name, binding.Name)
		}
		if stub.RateLimitName != nil {
			return nil, fmt.Errorf("mapping %d requires server-side rate limits", i+1)
		}
		for _, hook := range stub.Webhooks() {
			if err := hooks.validate(hook.URL); err != nil {
				return nil, fmt.Errorf("mapping %d: %w", i+1, err)
			}
		}
		if rule := stub.ScenarioRule(); rule != nil {
			store.states[rule.Name] = "Started"
		}
	}
	service := New(slog.Default(), nil, store, nil, nil)
	service.proxyOrigins = projectProxyOrigins{1: origins}
	if hooks != nil {
		service.webhooks = hooks.dispatcher
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Adapt a project-relative URL without changing the client's escaped path.
		local := r.Clone(r.Context())
		local.URL.Path = "/projects/1" + r.URL.Path
		if r.URL.RawPath != "" {
			local.URL.RawPath = "/projects/1" + r.URL.RawPath
		}
		service.ServeStub(w, local)
	}), nil
}

func (s *playbackStore) Stubs(context.Context, string) ([]models.RestStub, error) {
	return s.stubs, nil
}
func (s *playbackStore) Stub(context.Context, string, string) (models.RestStub, error) {
	return models.RestStub{}, sql.ErrNoRows
}

func (s *playbackStore) SelectRestScenario(_ context.Context, _ int, candidates []models.RestStub, bodyChecked bool) (models.RestStub, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, stub := range candidates {
		rule := stub.ScenarioRule()
		if rule != nil && rule.Required != "" && s.states[rule.Name] != rule.Required {
			continue
		}
		// Selection is retried after matching the request body; only that second
		// pass may advance a body-dependent rule.
		if rule != nil && rule.Next != "" && (bodyChecked || !stub.HasBodyPatterns()) {
			s.states[rule.Name] = rule.Next
		}
		return stub, true, nil
	}
	return models.RestStub{}, false, nil
}
