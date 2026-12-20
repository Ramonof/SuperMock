package rest

import (
	"encoding/json"
	"net/http"
)

// PlaybackDataQuery lets a Runner extension apply the native CSV predicate to
// the request after WireMock filters and URL template matching have run.
type PlaybackDataQuery struct {
	source     string
	allowEmpty bool
	remote     bool
	filter     csvFilter
}

func CompilePlaybackDataQuery(matcher json.RawMessage) (*PlaybackDataQuery, error) {
	binding, err := decodeWireDataExists(matcher, nil)
	if err != nil {
		return nil, err
	}
	filter, err := parseCSVFilter(binding)
	if err != nil {
		return nil, err
	}
	return &PlaybackDataQuery{source: wireDataID(binding), filter: filter, allowEmpty: binding.AllowEmpty, remote: binding.Kind == "database" || binding.SourceProjectID != 0}, nil
}

func (q *PlaybackDataQuery) Source() string { return q.source }

// Rows returns an empty line for a rejected candidate and a JSON array
// for an accepted candidate, including [] when matching is disabled.
func (q *PlaybackDataQuery) Rows(sources PlaybackSources, r *http.Request, params map[string]string, cookies map[string][]string) (string, error) {
	lookup := sources[q.source]
	if q.remote || lookup == nil {
		return "", nil
	}
	table, ok := lookup()
	if !ok {
		return "", nil
	}
	meta := newRequestMetadata(r, r.URL.Path)
	meta.pathParameters = params
	if cookies != nil {
		meta.cookies = cookies
	}
	if err := q.filter.prepareRequest(&meta, r); err != nil {
		return "", err
	}
	rows := q.filter.selectRows(table, meta)
	if len(rows.Rows) == 0 && !q.allowEmpty {
		return "", nil
	}
	return encodeDataRows(rows, maxTemplateOutput)
}
