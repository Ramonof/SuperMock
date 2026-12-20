package runnerext

import (
	"bytes"
	"encoding/json"
	"errors"

	"SuperStub/internal/domain/models"
)

// Only the loader can register destinations. Requests reference an approved
// group by mapping ID, even for mappings provided by a Java extension.
type callbackGroups map[string][]models.Webhook

func (e *Engine) callbacks(raw []byte) (callbackGroups, error) {
	var groups callbackGroups
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&groups); err != nil {
		return nil, err
	}
	for id, hooks := range groups {
		if id == "" || len(hooks) == 0 {
			return nil, errors.New("invalid webhook group")
		}
		if err := e.webhooks.Validate(hooks); err != nil {
			return nil, err
		}
	}
	return groups, nil
}

func (e *Engine) prepareCallbacks(raw []byte) func() {
	var q struct {
		workerRequest
		Mapping, Rows string
	}
	if json.Unmarshal(raw, &q) != nil || len(e.groups[q.Mapping]) == 0 || len(q.Body) > 1<<20+1 {
		return nil
	}
	req, err := q.request()
	if err != nil {
		return nil
	}
	return e.webhooks.Prepare(e.groups[q.Mapping], req, q.Body, q.Params, q.Cookies, q.Rows)
}
