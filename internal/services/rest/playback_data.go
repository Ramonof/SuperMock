package rest

import (
	"encoding/json"
	"net/http"
)

// PlaybackDataQuery lets a Runner extension apply the native CSV predicate to
// the request after WireMock filters and URL template matching have run.
type PlaybackDataQuery struct {
	source string
	filter csvFilter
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
	return &PlaybackDataQuery{source: binding.Name, filter: filter}, nil
}

func (q *PlaybackDataQuery) Source() string { return q.source }

func (q *PlaybackDataQuery) Rows(sources PlaybackSources, r *http.Request, params map[string]string, cookies map[string][]string) (string, error) {
	lookup := sources[q.source]
	if lookup == nil {
		return "[]", nil
	}
	table, ok := lookup()
	if !ok {
		return "[]", nil
	}
	meta := newRequestMetadata(r, r.URL.Path)
	meta.pathParameters = params
	if cookies != nil {
		meta.cookies = cookies
	}
	if err := q.filter.prepareRequest(&meta, r); err != nil {
		return "", err
	}
	return encodeDataRows(q.filter.selectRows(table, meta), maxTemplateOutput)
}
