package rest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"runtime"
	"syscall"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestResponseFaultsOnTCP(t *testing.T) {
	for _, fault := range []models.ResponseFault{models.EmptyResponse, models.RandomDataThenClose, models.MalformedChunk, models.ConnectionReset} {
		t.Run(string(fault), func(t *testing.T) {
			store := &testStore{stubs: []models.RestStub{{ID: 1, Method: "GET", Path: "/fail", Type: "text", ResponseBody: "configured", ResponseStatus: 201, Fault: fault}}}
			s := newTestService(store)
			done := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				s.ServeStub(w, r)
			}))
			defer server.Close()
			conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), 3*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(conn, "GET /projects/1/fail HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(conn)
			wantStatus := 0
			switch fault {
			case models.EmptyResponse:
				if len(raw) != 0 || err != nil {
					t.Fatalf("expected clean EOF, got %q, %v", raw, err)
				}
			case models.ConnectionReset:
				reset := error(syscall.ECONNRESET)
				if runtime.GOOS == "windows" {
					reset = syscall.Errno(10054) // WSAECONNRESET from Winsock.
				}
				if len(raw) != 0 || !errors.Is(err, reset) {
					t.Fatalf("expected TCP reset, got %q, %v", raw, err)
				}
			case models.RandomDataThenClose:
				if len(raw) == 0 || raw[0] != 0 || err != nil {
					t.Fatalf("expected invalid status line, got %q, %v", raw, err)
				}
			case models.MalformedChunk:
				wantStatus = 200
				res, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
				if err != nil || res.StatusCode != wantStatus {
					t.Fatalf("invalid headers: %q, %v", raw, err)
				}
				defer res.Body.Close()
				if _, err := io.ReadAll(res.Body); err == nil {
					t.Fatal("expected invalid chunk framing")
				}
			}
			<-done
			if len(store.logs) != 1 || !store.logs[0].Matched || store.logs[0].Status != wantStatus {
				t.Fatalf("journal: %+v", store.logs)
			}
		})
	}
}

func TestHTTP2FaultPreservesOtherStreams(t *testing.T) {
	store := &testStore{stubs: []models.RestStub{
		{ID: 1, Method: "POST", Path: "/fail", Type: "text", Fault: models.ConnectionReset},
		{ID: 2, Method: "POST", Path: "/ok", Type: "text", ResponseBody: "ready"},
	}}
	s := newTestService(store)
	server := httptest.NewUnstartedServer(http.HandlerFunc(s.ServeStub))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	var failedConn net.Conn
	for _, path := range []string{"/fail", "/ok"} {
		req, err := http.NewRequest("POST", server.URL+"/projects/1"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		var conn net.Conn
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { conn = info.Conn }}))
		resp, err := server.Client().Do(req)
		if path == "/fail" {
			if err == nil {
				resp.Body.Close()
				t.Fatal("expected aborted stream")
			}
			failedConn = conn
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if resp.ProtoMajor != 2 || conn != failedConn || string(body) != "ready" || err != nil {
			t.Fatalf("neighbor on same connection: %v %s %q %v", conn == failedConn, resp.Proto, body, err)
		}
	}
}

func TestResponseFaultMappingsAndSteps(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/broken"},"response":{"status":201,"body":"original","headers":{"X-Saved":"yes"},"fault":"CONNECTION_RESET_BY_PEER"}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil || stub.Fault != models.ConnectionReset {
		t.Fatal(stub, err)
	}
	data, err := json.Marshal(variantFromStub(stub))
	var variant openAPIVariant
	if err != nil || json.Unmarshal(data, &variant) != nil {
		t.Fatal(string(data), err)
	}
	out, err := mappingFromStub(variant.stub(1, "/broken", "GET"))
	if err != nil || out.Response.Fault != stub.Fault || out.Response.Status != 201 || *out.Response.Body != "original" || out.Response.Headers.first("X-Saved") != "yes" {
		t.Fatal(out, err)
	}
	steps, err := models.ParseResponseSteps(`[{},{ "fault":""},{"fault":"EMPTY_RESPONSE"}]`)
	if err != nil || steps[0].Apply(stub).Fault != stub.Fault || steps[1].Apply(stub).Fault != "" || steps[2].Apply(stub).Fault != models.EmptyResponse {
		t.Fatal(steps, err)
	}
	stub.ResponseSequence = `[{"fault":"invalid"}]`
	if err := validateRestStub(stub); err == nil {
		t.Fatal("invalid sequence fault accepted")
	}
	m.Response.Fault = "invalid"
	if _, err := m.stub(1); err == nil {
		t.Fatal("invalid imported fault accepted")
	}
}
