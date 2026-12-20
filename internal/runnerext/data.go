package runnerext

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
)

type workerRequest struct {
	Cookies             map[string][]string
	Method, URL, Scheme string
	Headers             http.Header
	Params              map[string]string
	Body                []byte
}

func (q *workerRequest) request() (*http.Request, error) {
	u, err := url.ParseRequestURI(q.URL)
	if err != nil {
		return nil, err
	}
	r := &http.Request{Method: q.Method, URL: u, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(q.Body))}
	for name, values := range q.Headers {
		for _, v := range values {
			r.Header.Add(name, v)
		}
	}
	r.Host = r.Header.Get("Host")
	if q.Scheme == "https" {
		r.TLS = &tls.ConnectionState{}
	}
	return r, nil
}

// The JVM supplies only the request seen by WireMock's matcher. The source and
// predicate are fixed by the last successfully installed mapping bundle.
func (e *Engine) lookup(line []byte) (string, error) {
	var q struct {
		workerRequest
		Index *int
	}
	if json.Unmarshal(line, &q) != nil || q.Index == nil || e.queries[*q.Index] == nil || len(q.Body) > 1<<20+1 {
		return "", errors.New("invalid extension data lookup")
	}
	r, err := q.request()
	if err != nil {
		return "", err
	}
	return e.queries[*q.Index].Rows(e.sources, r, q.Params, q.Cookies)
}
