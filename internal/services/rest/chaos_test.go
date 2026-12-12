package rest

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type chaosTestStore struct {
	testStore
	projects map[int]models.ChaosSettings
}

func (s *chaosTestStore) ChaosSettings(_ context.Context, project int) (models.ChaosSettings, error) {
	if cfg, ok := s.projects[project]; ok {
		return cfg, nil
	}
	return models.DefaultChaosSettings(), nil
}

func (s *chaosTestStore) PutChaosSettings(_ context.Context, project int, cfg models.ChaosSettings) error {
	s.projects[project] = cfg
	return nil
}

func TestProjectChaosManagementAndIsolation(t *testing.T) {
	store := &chaosTestStore{projects: map[int]models.ChaosSettings{}}
	store.stubs = []models.RestStub{{ID: 1, Name: "ok", Path: "/ok", Method: "GET", Type: "text", ResponseBody: "ready"}}
	service := New(nil, store, store, store, store)
	settings := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(method, "/chaos", strings.NewReader(body)), map[string]string{"project_id": "1"})
		service.ManageChaos(w, r)
		return w
	}
	mock := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", url, nil))
		return w
	}
	if w := settings("GET", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Fatal(w.Body.String(), w.Code)
	}
	const cfg = `{"enabled":true,"percentage":100,"modes":["http_error"],"statuses":[429]}`
	if w := settings("PUT", cfg); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, raw := range []string{"null", cfg + "{}", `{"unknown":1}`, `{"enabled":true}`,
		`{"percentage":-1}`, `{"percentage":101}`, `{"modes":["oops"]}`, `{"modes":["long_delay"],"delay_ms":0}`,
		`{"delay_ms":60001}`, `{"modes":["socket_reset","socket_reset"]}`, `{"modes":["http_error"]}`,
		`{"statuses":[399]}`, `{"statuses":[600]}`, `{"statuses":[500,500]}`} {
		if w := settings("PUT", raw); w.Code != 400 {
			t.Fatalf("accepted %s: %d", raw, w.Code)
		}
	}
	for _, route := range []string{"ok", "unknown", "graphql"} {
		if w := mock("/projects/1/" + route); w.Code != 429 {
			t.Fatal(route, w.Code)
		}
	}
	if len(store.logs) != 3 || store.logs[0].Matched || store.logs[0].Status != 429 || store.logs[0].StubID != nil {
		t.Fatal(store.logs)
	}
	if w := mock("/projects/2/ok"); w.Body.String() != "ready" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := settings("PUT", strings.Replace(cfg, "true", "false", 1)); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := mock("/projects/1/ok"); w.Body.String() != "ready" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestChooseChaosPercentageAndUniformModes(t *testing.T) {
	cfg := models.DefaultChaosSettings()
	cfg.Enabled, cfg.Percentage = true, 12.5
	for i, mode := range cfg.Modes {
		got := chooseChaos(cfg, func() float64 { return 0.12499 }, func(n int) int {
			if n != len(cfg.Modes) {
				t.Fatal("unequal mode weights", n)
			}
			return i
		})
		if got != mode {
			t.Fatal(i, got)
		}
	}
	for _, percent := range []float64{12.5, 0} {
		cfg.Percentage = percent
		if got := chooseChaos(cfg, func() float64 { return .125 }, nil); got != "" {
			t.Fatal(got)
		}
	}
}

func TestChaosDelayContinuesDispatchAndHonorsCancellation(t *testing.T) {
	cfg := models.ChaosSettings{Enabled: true, Percentage: 100, Modes: []models.ChaosMode{models.ChaosDelay}, DelayMs: 12}
	store := &chaosTestStore{projects: map[int]models.ChaosSettings{1: cfg}}
	service := New(nil, store, store, store, store)
	started := time.Now()
	w := httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/missing", nil))
	if w.Code != 404 || time.Since(started) < 12*time.Millisecond || len(store.logs) != 1 {
		t.Fatal(w.Code, time.Since(started), store.logs)
	}
	cfg.DelayMs = 60000
	store.projects[1] = cfg
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service.ServeStub(httptest.NewRecorder(), httptest.NewRequest("GET", "/projects/1/missing", nil).WithContext(ctx))
	if len(store.logs) != 1 {
		t.Fatal("cancelled call advanced to matching")
	}
}

func TestChaosTransportModes(t *testing.T) {
	for _, mode := range []models.ChaosMode{models.ChaosClose, models.ChaosReset, models.ChaosInvalid} {
		t.Run(string(mode), func(t *testing.T) {
			store := &chaosTestStore{projects: map[int]models.ChaosSettings{1: {Enabled: true, Percentage: 100, Modes: []models.ChaosMode{mode}}}}
			service := New(nil, store, store, store, store)
			server := httptest.NewServer(http.HandlerFunc(service.ServeStub))
			defer server.Close()
			conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), 3*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(conn, "GET /projects/1/missing HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(conn)
			switch mode {
			case models.ChaosInvalid:
				if !strings.HasPrefix(string(body), "HTTP/1.1 200 OK\r\n\x00") || err != nil {
					t.Fatal(body, err)
				}
			case models.ChaosClose:
				if len(body) != 0 || err != nil {
					t.Fatal(body, err)
				}
			case models.ChaosReset:
				if len(body) != 0 || err == nil {
					t.Fatal(body, err)
				}
				if e, ok := err.(net.Error); ok && e.Timeout() {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestProjectChaosUsesConfiguredErrorCodes(t *testing.T) {
	cfg := models.ChaosSettings{Enabled: true, Percentage: 100, Modes: []models.ChaosMode{models.ChaosStatus}, Statuses: []int{400, 501, 599}}
	store := &chaosTestStore{projects: map[int]models.ChaosSettings{1: cfg}}
	service := New(nil, store, store, store, store)
	for i := 0; i < 30; i++ {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/ok", nil))
		if !slices.Contains(cfg.Statuses, w.Code) {
			t.Fatal(w.Code)
		}
	}
}
