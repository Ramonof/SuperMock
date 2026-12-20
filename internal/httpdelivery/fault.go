package httpdelivery

import (
	"crypto/rand"
	"crypto/tls"
	"io"
	"net"
	"net/http"

	"SuperStub/internal/domain/models"
)

// Project chaos can corrupt the headers immediately after a valid status line.
const InvalidHTTPHeaders models.ResponseFault = "INVALID_HTTP_HEADERS"

// SendFault reports whether HTTP headers made it to the client and
// whether the caller must abort the current HTTP stream after logging.
func SendFault(w http.ResponseWriter, fault models.ResponseFault) (headersSent, abort bool) {
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		// HTTP/2 shares one connection between requests. Only abort this stream.
		if fault == models.MalformedChunk {
			w.WriteHeader(http.StatusOK)
			headersSent = http.NewResponseController(w).Flush() == nil
		}
		return headersSent, true
	}
	if fault == models.ConnectionReset {
		if tlsConn, ok := conn.(*tls.Conn); ok {
			conn = tlsConn.NetConn()
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.SetLinger(0)
		}
	}
	defer conn.Close()
	switch fault {
	case InvalidHTTPHeaders, models.RandomDataThenClose:
		if fault == InvalidHTTPHeaders {
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n")
		}
		var noise [32]byte
		_, _ = rand.Read(noise[1:]) // The leading NUL guarantees invalid HTTP framing.
		_, _ = conn.Write(noise[:])
	case models.MalformedChunk:
		const headers = "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n"
		n, _ := io.WriteString(conn, headers+"invalid-chunk-size\r\n")
		if n >= len(headers) {
			headersSent = true
		}
	}
	return headersSent, false
}
