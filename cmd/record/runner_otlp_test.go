package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"SuperStub/internal/runnerotel"
	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logpb "go.opentelemetry.io/proto/otlp/logs/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

func TestRunnerTelemetryOffAndInvalid(t *testing.T) {
	resetRunnerTelemetry(t)
	for _, key := range []string{"OTEL_TRACES_EXPORTER", "OTEL_METRICS_EXPORTER", "OTEL_LOGS_EXPORTER"} {
		t.Setenv(key, "")
	}
	if p, err := runnerotel.New(t.Context(), io.Discard); err != nil || p != nil {
		t.Fatal("default must be off", err)
	}
	t.Setenv("OTEL_LOGS_EXPORTER", "console")
	t.Setenv("OTEL_SDK_DISABLED", "true")
	if p, err := runnerotel.New(t.Context(), io.Discard); err != nil || p != nil {
		t.Fatal("SDK not disabled", err)
	}
	t.Setenv("OTEL_SDK_DISABLED", "false")
	t.Setenv("OTEL_LOGS_EXPORTER", "otlp")
	for key, value := range map[string]string{
		"OTEL_EXPORTER_OTLP_PROTOCOL":      "unknown",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT": "https://private-value@localhost",
		"OTEL_EXPORTER_OTLP_ENDPOINT":      "file:///private-value",
		"OTEL_METRICS_EXPORTER":            "none,console",
	} {
		t.Setenv(key, value)
		p, err := runnerotel.New(t.Context(), io.Discard)
		if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "private-value") || p != nil {
			t.Error(key, err)
		}
		t.Setenv(key, "")
	}
}

type collectorData struct {
	mu      sync.Mutex
	traces  *traces.ExportTraceServiceRequest
	logs    *logs.ExportLogsServiceRequest
	metrics *metrics.ExportMetricsServiceRequest
}

func (d *collectorData) store(message proto.Message) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch m := message.(type) {
	case *traces.ExportTraceServiceRequest:
		d.traces = m
	case *logs.ExportLogsServiceRequest:
		d.logs = m
	case *metrics.ExportMetricsServiceRequest:
		d.metrics = m
	}
}

func (d *collectorData) httpCollector(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-protobuf" || r.Header.Get("X-Test") != "local" {
			t.Errorf("unexpected OTLP request %s %s", r.Method, r.URL.Path)
		}
		var dest proto.Message
		switch r.URL.Path {
		case "/collector/v1/traces":
			dest = new(traces.ExportTraceServiceRequest)
		case "/collector/v1/metrics":
			dest = new(metrics.ExportMetricsServiceRequest)
		case "/special-logs":
			dest = new(logs.ExportLogsServiceRequest)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		b, err := io.ReadAll(r.Body)
		if err != nil || proto.Unmarshal(b, dest) != nil {
			t.Error("not an OTLP protobuf request", err)
			w.WriteHeader(400)
			return
		}
		d.store(dest)
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(200)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "x-test=local")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", srv.URL+"/special-logs")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", "http/protobuf")
	return srv.URL + "/collector"
}

type traceCollector struct {
	traces.UnimplementedTraceServiceServer
	data *collectorData
}

func (c traceCollector) Export(_ context.Context, m *traces.ExportTraceServiceRequest) (*traces.ExportTraceServiceResponse, error) {
	c.data.store(m)
	return new(traces.ExportTraceServiceResponse), nil
}

type logCollector struct {
	logs.UnimplementedLogsServiceServer
	data *collectorData
}

func (c logCollector) Export(_ context.Context, m *logs.ExportLogsServiceRequest) (*logs.ExportLogsServiceResponse, error) {
	c.data.store(m)
	return new(logs.ExportLogsServiceResponse), nil
}

type metricCollector struct {
	metrics.UnimplementedMetricsServiceServer
	data *collectorData
}

func (c metricCollector) Export(_ context.Context, m *metrics.ExportMetricsServiceRequest) (*metrics.ExportMetricsServiceResponse, error) {
	c.data.store(m)
	return new(metrics.ExportMetricsServiceResponse), nil
}

func (d *collectorData) grpcCollector(t *testing.T) string {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	traces.RegisterTraceServiceServer(srv, traceCollector{data: d})
	logs.RegisterLogsServiceServer(srv, logCollector{data: d})
	metrics.RegisterMetricsServiceServer(srv, metricCollector{data: d})
	go srv.Serve(listener)
	t.Cleanup(srv.Stop)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "grpc")
	return "http://" + listener.Addr().String()
}

func telemetryAttribute(attributes []*common.KeyValue, key string) *common.AnyValue {
	for _, a := range attributes {
		if a.Key == key {
			return a.Value
		}
	}
	return nil
}

func TestRunnerTelemetryOTLP(t *testing.T) {
	for _, transport := range []string{"http/protobuf", "grpc"} {
		t.Run(transport, func(t *testing.T) {
			resetRunnerTelemetry(t)
			data := new(collectorData)
			var endpoint string
			if transport == "grpc" {
				endpoint = data.grpcCollector(t)
			} else {
				endpoint = data.httpCollector(t)
			}
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)
			t.Setenv("OTEL_TRACES_EXPORTER", "otlp")
			t.Setenv("OTEL_METRICS_EXPORTER", "otlp")
			t.Setenv("OTEL_LOGS_EXPORTER", "console,otlp")
			t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment.name=testing")
			dir := t.TempDir()
			writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
			writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: GET, urlPath: /broken}
    response: {status: 503, body: hidden-response}
`)
			out := runTelemetryFixture(t, dir, true, 2, func(urls []string) {
				req, _ := http.NewRequest("GET", urls[0]+"/broken?key=hidden-query", nil)
				req.Header.Set("Traceparent", "00-11223344556677889900112233445566-1122334455667788-01")
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != 503 {
					t.Fatal(res.Status)
				}
			})
			if strings.Count(out, "HTTP request completed") != 1 || strings.Contains(out, "hidden-") {
				t.Fatal("incorrect console log export")
			}
			data.mu.Lock()
			defer data.mu.Unlock()
			if len(data.traces.GetResourceSpans()) != 1 || len(data.logs.GetResourceLogs()) != 1 || len(data.metrics.GetResourceMetrics()) != 1 {
				t.Fatalf("missing exports traces=%t logs=%t metrics=%t", data.traces != nil, data.logs != nil, data.metrics != nil)
			}
			resource := data.traces.ResourceSpans[0]
			if telemetryAttribute(resource.Resource.Attributes, "deployment.environment.name").GetStringValue() != "testing" || telemetryAttribute(resource.Resource.Attributes, "service.name").GetStringValue() != "supermock-runner" {
				t.Fatal(resource.Resource)
			}
			span := resource.ScopeSpans[0].Spans[0]
			record := data.logs.ResourceLogs[0].ScopeLogs[0].LogRecords[0]
			if span.Kind != tracepb.Span_SPAN_KIND_SERVER || span.Status.GetCode() != tracepb.Status_STATUS_CODE_ERROR || hex.EncodeToString(span.ParentSpanId) != "1122334455667788" || !bytes.Equal(span.TraceId, record.TraceId) || !bytes.Equal(span.SpanId, record.SpanId) || record.SeverityNumber != logpb.SeverityNumber_SEVERITY_NUMBER_ERROR {
				t.Fatal(span, record)
			}
			var count uint64
			for _, m := range data.metrics.ResourceMetrics[0].ScopeMetrics[0].Metrics {
				if m.Name != "http.server.request.duration" || m.Unit != "s" {
					continue
				}
				for _, point := range m.GetHistogram().GetDataPoints() {
					if telemetryAttribute(point.Attributes, "http.response.status_code").GetIntValue() == 503 && telemetryAttribute(point.Attributes, "supermock.service").GetStringValue() == "shop" {
						count += point.Count
					}
				}
			}
			if count != 1 {
				t.Fatal("duration count", count)
			}
			for _, m := range []proto.Message{data.traces, data.logs, data.metrics} {
				b, err := proto.Marshal(m)
				if err != nil || bytes.Contains(b, []byte("hidden-")) || bytes.Contains(b, []byte("/broken")) {
					t.Error("unexpected request details", err)
				}
			}
		})
	}
}
