package rest

import (
	"crypto/rand"
	"crypto/tls"
	"io"
	"net"
	"net/http"

	"SuperStub/internal/domain/models"
)

// Project chaos can corrupt the headers immediately after a valid status line.
const invalidHTTPHeaders models.ResponseFault = "INVALID_HTTP_HEADERS"

// Returns true when net/http must abort the stream after recording the request.
func sendResponseFault(w *responseStatusWriter, fault models.ResponseFault) bool {
	w.noResponse = true
	w.validation.graph.capture = nil
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		// HTTP/2 shares one connection between requests. Only abort this stream.
		if fault == models.MalformedChunk {
			w.WriteHeader(http.StatusOK)
			w.noResponse = w.FlushError() != nil
		}
		return true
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
	case invalidHTTPHeaders, models.RandomDataThenClose:
		if fault == invalidHTTPHeaders {
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n")
		}
		var noise [32]byte
		_, _ = rand.Read(noise[1:]) // The leading NUL guarantees invalid HTTP framing.
		_, _ = conn.Write(noise[:])
	case models.MalformedChunk:
		const headers = "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n"
		n, _ := io.WriteString(conn, headers+"invalid-chunk-size\r\n")
		if n >= len(headers) {
			w.noResponse = false
			w.statusCode = http.StatusOK
		}
	}
	return false
}
