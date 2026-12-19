package rest

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
)

func collectionMatchers(req collectionRequest, vars map[string]string) (*models.RequestConditions, error) {
	var c models.RequestConditions
	value := func(raw string, limit int) (string, error) {
		text, err := expandCollectionValue(raw, vars, limit)
		if err != nil {
			return "", err
		}
		if strings.Contains(text, "{{") {
			return "", errors.New("unresolved Postman variable")
		}
		return text, nil
	}
	fields := func(entries []collectionHeader, header bool) (map[string]models.StringMatcher, error) {
		result := map[string]models.StringMatcher{}
		for _, entry := range entries {
			if entry.Disabled {
				continue
			}
			key := entry.Key
			if header {
				key = http.CanonicalHeaderKey(strings.TrimSpace(key))
				switch key {
				case "Authorization", "Proxy-Authorization", "Cookie", "X-Api-Key", "Host", "Content-Length", "Connection", "Transfer-Encoding":
					continue
				}
			}
			if _, exists := result[key]; exists || key == "" {
				return nil, errors.New("empty or repeated Postman matcher key")
			}
			text, err := value(entry.Value, 8192)
			if err != nil {
				return nil, err
			}
			result[key] = models.StringMatcher{EqualTo: &text}
		}
		return result, nil
	}
	if req.Header != nil {
		var headers []collectionHeader
		if json.Unmarshal(req.Header, &headers) != nil {
			var raw string
			if json.Unmarshal(req.Header, &raw) != nil {
				return nil, errors.New("invalid Postman headers")
			}
			for _, line := range strings.Split(raw, "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				key, v, ok := strings.Cut(line, ":")
				if !ok {
					return nil, errors.New("invalid Postman header")
				}
				headers = append(headers, collectionHeader{Key: key, Value: strings.TrimSpace(v)})
			}
		}
		var err error
		if c.Headers, err = fields(headers, true); err != nil {
			return nil, err
		}
	}
	if req.Body != nil {
		var body struct {
			Mode       string
			Raw        *string
			URLEncoded []collectionHeader
			Disabled   bool
		}
		if json.Unmarshal(req.Body, &body) != nil {
			return nil, errors.New("invalid Postman request body")
		}
		if !body.Disabled {
			switch body.Mode {
			case "raw":
				if body.Raw == nil {
					return nil, errors.New("missing raw Postman request body")
				}
				text, err := value(*body.Raw, 1<<20)
				if err != nil {
					return nil, err
				}
				c.BodyPatterns = []models.BodyMatcher{models.RecordedBodyMatcher([]byte(text))}
			case "urlencoded":
				var err error
				if c.FormParameters, err = fields(body.URLEncoded, false); err != nil {
					return nil, err
				}
			case "", "none":
				if body.Raw != nil || body.URLEncoded != nil {
					return nil, errors.New("missing Postman body mode")
				}
			default:
				return nil, errors.New("unsupported Postman request body mode")
			}
		}
	}
	if c.Count() == 0 {
		return nil, nil
	}
	return &c, nil
}

// WireMock scenarios cycle back to Started after the last example, preserving
// the order of the Postman response sequence without dropping any examples.
func readCollectionImport(data []byte) (ImportMappings, error) {
	stubs, err := parseCollection(data, 1, true)
	if err != nil {
		return nil, err
	}
	var result ImportMappings
	for _, s := range stubs {
		steps, err := models.ParseResponseSteps(s.ResponseSequence)
		if err != nil {
			return nil, err
		}
		if len(steps) == 0 {
			m, err := mappingFromStub(s)
			if err != nil {
				return nil, err
			}
			result = append(result, m)
			continue
		}
		id := sha256.Sum256([]byte(s.Name + "\x00" + importRouteKey(s)))
		state := "Started"
		for i, step := range steps {
			m, err := mappingFromStub(step.Apply(s))
			if err != nil {
				return nil, err
			}
			m.Name = fmt.Sprintf("%s [%d]", s.Name, i+1)
			m.ScenarioName = fmt.Sprintf("Postman %x", id[:16])
			m.RequiredState = state
			state = fmt.Sprintf("example %d", i+2)
			if i == len(steps)-1 {
				state = "Started"
			}
			m.NewState = state
			result = append(result, m)
		}
	}
	return result, nil
}
