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
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockidp"
	"SuperStub/internal/mockjwt"
	"SuperStub/internal/runnerproxy"
)

// A local instance owns an immutable snapshot. Synthetic IDs have meaning
// only inside this snapshot, so two services may use the same scenario name.
type playbackStore struct {
	samlKeys      func() (*mockidp.SAMLKeys, error)
	identityKeys  func() (*mockjwt.Keys, error)
	fileTemplates map[int]PlaybackFileTemplate
	bodyFiles     map[int]bool
	openAPI       *PlaybackOpenAPI
	graphQL       *PlaybackGraphQL
	stubs         []models.RestStub
	sources       PlaybackSources
	mu            sync.Mutex
	states        map[string]string
	dynamic       playbackValues
	limits        *PlaybackRateLimits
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
	return NewPlaybackWithOptions(data, PlaybackOptions{Sources: sources, Missing: missing, ProxyOrigins: origins})
}

type PlaybackOptions struct {
	// Zero-based positions before file inlining. A non-nil slice enables tracking even on an initially empty snapshot.
	BodyFiles     []int
	FileTemplates map[int]PlaybackFileTemplate
	OpenAPI       *PlaybackOpenAPI
	GraphQL       *PlaybackGraphQL
	// ReferencedSources collects the local CSV names of a candidate snapshot.
	// The caller publishes this set only after the entire load succeeds.
	ReferencedSources map[string]bool
	Sources           PlaybackSources
	Missing           func(stub, ref string)
	ProxyOrigins      runnerproxy.Origins
	Webhooks          *PlaybackWebhooks
	RateLimits        *PlaybackRateLimits
}

func NewPlaybackWithOptions(data []byte, options PlaybackOptions) (http.Handler, error) {
	sources, missing, hooks := options.Sources, options.Missing, options.Webhooks
	var bundle wireBundle
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) || decoder.Decode(&bundle) != nil || bundle.Mappings == nil {
		return nil, errors.New("expected a WireMock mappings bundle")
	}
	origins := maps.Clone(options.ProxyOrigins)
	stubs, _, err := compileWireMappings(1, bundle.Mappings)
	if err != nil {
		return nil, err
	}
	store := &playbackStore{fileTemplates: options.FileTemplates, openAPI: options.OpenAPI, graphQL: options.GraphQL, limits: options.RateLimits, sources: sources, stubs: stubs, states: make(map[string]string)}
	store.identityKeys = sync.OnceValues(mockjwt.Ephemeral)
	store.samlKeys = sync.OnceValues(mockidp.NewSAMLKeys)
	if len(options.BodyFiles) > 0 {
		store.bodyFiles = make(map[int]bool, len(options.BodyFiles))
		for _, index := range options.BodyFiles {
			store.bodyFiles[index+1] = true
		}
	}
	for i := range stubs {
		stub := &stubs[i]
		stub.ID = i + 1
		if files, ok := store.fileTemplates[i]; ok {
			if err := files.validate(*stub); err != nil {
				return nil, fmt.Errorf("mapping %d: %w", i+1, err)
			}
		}
		if err := checkProxyOrigin(*stub, origins); err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, err)
		}
		if binding := stub.CSVBinding(); binding != nil {
			if sources[binding.Name] == nil || binding.SourceProjectID != 0 || binding.Kind == "database" {
				if missing != nil {
					missing(stub.Name, binding.Name)
				}
			} else if options.ReferencedSources != nil {
				options.ReferencedSources[binding.Name] = true
			}
		}
		if err := store.limits.bind(stub); err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, err)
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
		// Neither a failed body match nor a rejected request advances the scenario.
		if !bodyChecked && stub.HasBodyPatterns() {
			return stub, true, nil
		}
		if name := stub.EffectiveRateLimit; name != "" {
			if retry := s.limits.buckets[name].take(time.Now()); retry > 0 {
				return stub, true, &models.RateLimitExceeded{RetryAfter: retry}
			}
		}
		if rule != nil && rule.Next != "" {
			s.states[rule.Name] = rule.Next
		}
		return stub, true, nil
	}
	return models.RestStub{}, false, nil
}
