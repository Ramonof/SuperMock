package runnerproxy

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

type originSpelling struct {
	from, to string
}

type OriginRewrite struct {
	spellings []originSpelling
	basePath  string
}

func NewOriginRewrite(base *url.URL, local, scheme string) *OriginRewrite {
	result := &OriginRewrite{basePath: strings.TrimRight(base.EscapedPath(), "/")}
	hosts := []string{base.Host}
	defaultPort := "80"
	if base.Scheme == "https" {
		defaultPort = "443"
	}
	if base.Port() == "" {
		hosts = []string{base.Host + ":" + defaultPort, base.Host}
	} else if base.Port() == defaultPort {
		hosts = append(hosts, strings.TrimSuffix(base.Host, ":"+defaultPort))
	}
	for _, host := range hosts {
		result.spellings = append(result.spellings,
			originSpelling{base.Scheme + "://" + host, scheme + "://" + local},
			originSpelling{"//" + host, "//" + local},
			originSpelling{host, local})
	}
	return result
}

func authorityByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		b == '.' || b == '-' || b == '_' || b == ':' || b == '@' || b >= 128
}

// A negative length means the next read is needed to decide the match.
func (r *OriginRewrite) match(src []byte, final bool) (int, string) {
	for _, spelling := range r.spellings {
		n := len(spelling.from)
		common := min(len(src), n)
		if !bytes.EqualFold(src[:common], []byte(spelling.from[:common])) {
			continue
		}
		if !final && len(src) <= n {
			return -1, ""
		}
		if len(src) < n || len(src) > n && authorityByte(src[n]) {
			continue
		}
		path := src[n:]
		common = min(len(path), len(r.basePath))
		if r.basePath != "" && string(path[:common]) == r.basePath[:common] {
			if !final && len(path) <= len(r.basePath) {
				return -1, ""
			}
			if len(path) == len(r.basePath) || len(path) > len(r.basePath) && strings.IndexByte("/?#\"'<> \t\r\n", path[len(r.basePath)]) >= 0 {
				n += len(r.basePath)
			}
		}
		return n, spelling.to
	}
	return 0, ""
}

// Emit all complete matches and non-matches immediately, including SSE events.
func (r *OriginRewrite) chunk(data []byte, prev byte, final bool) ([]byte, int) {
	var out []byte
	start, pos := 0, 0
	for pos < len(data) {
		if !authorityByte(prev) {
			n, replacement := r.match(data[pos:], final)
			if n < 0 {
				break
			}
			if n > 0 {
				out = append(out, data[start:pos]...)
				out = append(out, replacement...)
				pos += n
				prev, start = data[pos-1], pos
				continue
			}
		}
		prev = data[pos]
		pos++
	}
	if out == nil {
		return data[:pos], pos
	}
	return append(out, data[start:pos]...), pos
}

// Only live responses point at the recorder. Saved captures keep their upstream
// values so a transient local port never becomes part of an exported mapping.
func (r *OriginRewrite) Prepare(h http.Header, method string, status int) bool {
	return r.prepare(h, method, status, false)
}

// Only proxy stubs buffer the result before sending it to the client.
// A streaming recorder cannot roll back a corrupt compressed response.
func (r *OriginRewrite) prepare(h http.Header, method string, status int, allowGzip bool) bool {
	if r == nil {
		return false
	}
	media, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
	for key, values := range h {
		for i, value := range values {
			v, _ := r.chunk([]byte(value), 0, true)
			h[key][i] = string(v)
		}
	}
	encoding := strings.TrimSpace(strings.Join(h.Values("Content-Encoding"), ","))
	charset := strings.ToLower(params["charset"])
	textual := strings.HasPrefix(media, "text/") || media == "application/json" || media == "application/xml" ||
		media == "application/javascript" || media == "application/x-www-form-urlencoded" ||
		strings.HasSuffix(media, "+json") || strings.HasSuffix(media, "+xml")
	if !textual || (charset != "" && charset != "utf-8" && charset != "us-ascii") ||
		(encoding != "" && !strings.EqualFold(encoding, "identity") && !(allowGzip && gzipEncoding(encoding))) || status == 206 || h.Get("Content-Range") != "" {
		return false
	}
	for _, k := range []string{"Content-Length", "ETag", "Content-MD5", "Digest", "Content-Digest", "Repr-Digest", "Accept-Ranges"} {
		h.Del(k)
	}
	return method != http.MethodHead && status != 204 && status != 304
}

func (r *OriginRewrite) CopyBody(w io.Writer, src io.Reader, change bool) error {
	if !change {
		_, err := io.Copy(w, src)
		return err
	}
	var prev byte
	var pending []byte
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		pending = append(pending, buf[:n]...)
		data, used := r.chunk(pending, prev, err != nil)
		if len(data) > 0 {
			if _, writeErr := w.Write(data); writeErr != nil {
				return writeErr
			}
		}
		if used > 0 {
			prev = pending[used-1]
			pending = pending[:copy(pending, pending[used:])]
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
