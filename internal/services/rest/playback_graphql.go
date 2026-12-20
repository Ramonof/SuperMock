package rest

import (
	"bytes"
	"io"
	"net/http"

	"SuperStub/internal/graphql"
)

// PlaybackGraphQL identifies a GraphQL service. Its zero value accepts
// explicit mappings only, until a schema is added during reload.
type PlaybackGraphQL struct{ entry *graphSchemaEntry }

func NewPlaybackGraphQL(document []byte) (*PlaybackGraphQL, error) {
	schema, err := graphql.CompileProjectSchema(string(document), false)
	if err != nil {
		return nil, err
	}
	return &PlaybackGraphQL{entry: &graphSchemaEntry{schema: schema, mode: "off"}}, nil
}

// Fallback is called only when the Java matcher found no explicit mapping.
// Status zero leaves ordinary HTTP misses to WireMock.
func (g *PlaybackGraphQL) Fallback(r *http.Request, body []byte) (int, []byte) {
	if g == nil || g.entry == nil {
		return 0, nil
	}
	if !graphRoute(r.URL.Path, nil) && (len(body) > 1<<20 || !graphql.HasOperation(r, body)) {
		return 0, nil
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return generatedGraphQLResponse(nil, r, g.entry)
}
