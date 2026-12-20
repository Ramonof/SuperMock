package runnerproxy

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"
)

type gzipKey struct{}
type gzipBody struct {
	encoded, decoded []byte
	declared         bool
}

type peekBody struct {
	*bufio.Reader
	io.Closer
}

func gzipEncoding(s string) bool {
	return strings.EqualFold(s, "gzip") || strings.EqualFold(s, "x-gzip")
}

// DecodeGzip makes the decompressed body available to both Runner engines.
// Keep the original headers for request matching and the wire bytes for proxying.
// A zero status means the request is ready for the selected handler.
func DecodeGzip(r *http.Request) (*http.Request, int) {
	return decodeGzip(r, MaxBody)
}

func decodeGzip(r *http.Request, limit int64) (*http.Request, int) {
	encoding := strings.TrimSpace(strings.Join(r.Header.Values("Content-Encoding"), ","))
	declared := gzipEncoding(encoding)
	if !declared {
		// Leave other encodings (including chains of encodings) untouched.
		if encoding != "" || r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
			return r, 0
		}
		// Like WireMock's servlet adapter, also recognize the gzip signature.
		// Do not buffer an ordinary request body just to identify it.
		b := bufio.NewReaderSize(r.Body, 16)
		prefix, _ := b.Peek(2)
		r.Body = peekBody{b, r.Body}
		if !bytes.Equal(prefix, []byte{0x1f, 0x8b}) {
			return r, 0
		}
	}
	if r.Body == nil {
		return nil, http.StatusBadRequest
	}
	if r.ContentLength > limit {
		return nil, http.StatusRequestEntityTooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if int64(len(raw)) > limit {
		return nil, http.StatusRequestEntityTooLarge
	}
	if err != nil {
		return nil, http.StatusBadRequest
	}
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, http.StatusBadRequest
	}
	defer reader.Close()
	// Read through EOF to verify all member checksums before advancing a scenario.
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if int64(len(data)) > limit {
		return nil, http.StatusRequestEntityTooLarge
	}
	if err != nil {
		return nil, http.StatusBadRequest
	}
	local := r.WithContext(context.WithValue(r.Context(), gzipKey{}, gzipBody{raw, data, declared}))
	local.Body = io.NopCloser(bytes.NewReader(data))
	local.ContentLength = int64(len(data))
	local.GetBody = nil
	return local, 0
}

// A proxy rule or Java filter may have changed either the body or its encoding.
func outboundBody(ctx context.Context, headers http.Header, body []byte) ([]byte, error) {
	original, ok := ctx.Value(gzipKey{}).(gzipBody)
	if !ok {
		return body, nil
	}
	encoding := strings.TrimSpace(strings.Join(headers.Values("Content-Encoding"), ","))
	compressed := gzipEncoding(encoding)
	if bytes.Equal(body, original.decoded) && (compressed || !original.declared && encoding == "") {
		return original.encoded, nil
	}
	if !compressed {
		return body, nil
	}
	var buf limitedBuffer
	z := gzip.NewWriter(&buf)
	if _, err := z.Write(body); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
