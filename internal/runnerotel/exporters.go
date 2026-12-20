// Package runnerotel owns the providers for one serve session. It does not
// change global providers in the CLI or enable export for recording.
package runnerotel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutlog"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

const scope = "supermock/runner"

type destination struct {
	kind         string
	localDefault bool
}

func destinations(signal string) ([]destination, error) {
	key := "OTEL_" + signal + "_EXPORTER"
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if raw == "" || raw == "none" {
		return nil, nil
	}
	var out []destination
	seen := map[string]bool{}
	for _, s := range strings.Split(raw, ",") {
		name := strings.TrimSpace(s)
		if seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case "console":
			out = append(out, destination{kind: "console"})
		case "otlp":
			d, err := otlpDestination(signal)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		default:
			return nil, fmt.Errorf("%s: expected none, console or otlp", key)
		}
	}
	return out, nil
}

func otlpDestination(signal string) (destination, error) {
	setting := func(option string) (string, string) {
		key := "OTEL_EXPORTER_OTLP_" + signal + "_" + option
		if os.Getenv(key) == "" {
			key = "OTEL_EXPORTER_OTLP_" + option
		}
		return key, os.Getenv(key)
	}
	key, protocol := setting("PROTOCOL")
	switch protocol {
	case "":
		protocol = "http/protobuf"
	case "http/protobuf", "grpc":
	default:
		return destination{}, fmt.Errorf("%s: expected http/protobuf or grpc", key)
	}
	key, endpoint := setting("ENDPOINT")
	if endpoint != "" {
		u, err := url.Parse(endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return destination{}, fmt.Errorf("%s: expected an HTTP(S) endpoint without credentials, query or fragment", key)
		}
	}
	// With no endpoint the OTLP spec uses plain HTTP on localhost. An
	// explicit endpoint always leaves TLS and certificates to the SDK.
	_, insecure := setting("INSECURE")
	return destination{kind: protocol, localDefault: endpoint == "" && insecure == ""}, nil
}

func (d destination) traces(ctx context.Context, out io.Writer) (sdktrace.SpanExporter, error) {
	switch d.kind {
	case "console":
		return stdouttrace.New(stdouttrace.WithWriter(out))
	case "grpc":
		if d.localDefault {
			return otlptracegrpc.New(ctx, otlptracegrpc.WithInsecure())
		}
		return otlptracegrpc.New(ctx)
	default:
		if d.localDefault {
			return otlptracehttp.New(ctx, otlptracehttp.WithInsecure())
		}
		return otlptracehttp.New(ctx)
	}
}

func (d destination) metrics(ctx context.Context, out io.Writer) (sdkmetric.Exporter, error) {
	switch d.kind {
	case "console":
		return stdoutmetric.New(stdoutmetric.WithWriter(out))
	case "grpc":
		if d.localDefault {
			return otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithInsecure())
		}
		return otlpmetricgrpc.New(ctx)
	default:
		if d.localDefault {
			return otlpmetrichttp.New(ctx, otlpmetrichttp.WithInsecure())
		}
		return otlpmetrichttp.New(ctx)
	}
}

func (d destination) logs(ctx context.Context, out io.Writer) (sdklog.Exporter, error) {
	switch d.kind {
	case "console":
		return stdoutlog.New(stdoutlog.WithWriter(out))
	case "grpc":
		if d.localDefault {
			return otlploggrpc.New(ctx, otlploggrpc.WithInsecure())
		}
		return otlploggrpc.New(ctx)
	default:
		if d.localDefault {
			return otlploghttp.New(ctx, otlploghttp.WithInsecure())
		}
		return otlploghttp.New(ctx)
	}
}

// Start batch workers only after every exporter for the signal is ready.
func buildExporters[T interface{ Shutdown(context.Context) error }](ctx context.Context, out io.Writer, destinations []destination, create func(destination, context.Context, io.Writer) (T, error)) ([]T, error) {
	exporters := make([]T, 0, len(destinations))
	for _, d := range destinations {
		e, err := create(d, ctx, out)
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for _, previous := range exporters {
				_ = previous.Shutdown(cleanup)
			}
			return nil, err
		}
		exporters = append(exporters, e)
	}
	return exporters, nil
}

// New returns nil for the default (all signals off). Validate every signal
// before creating a provider or opening a listener.
func New(ctx context.Context, out io.Writer) (result *Provider, err error) {
	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return nil, nil
	}
	traces, err := destinations("TRACES")
	if err != nil {
		return nil, err
	}
	metrics, err := destinations("METRICS")
	if err != nil {
		return nil, err
	}
	logs, err := destinations("LOGS")
	if err != nil {
		return nil, err
	}
	if len(traces)+len(metrics)+len(logs) == 0 {
		return nil, nil
	}
	res, err := resource.New(ctx, resource.WithAttributes(attribute.String("service.name", "supermock-runner")), resource.WithTelemetrySDK(), resource.WithFromEnv())
	if err != nil {
		return nil, errors.New("invalid OTEL_RESOURCE_ATTRIBUTES")
	}
	p := new(Provider)
	defer func() {
		if result == nil {
			_ = p.Shutdown()
		}
	}()
	if len(traces) > 0 {
		opts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
		exporters, err := buildExporters(ctx, out, traces, destination.traces)
		if err != nil {
			return nil, errors.New("cannot configure OTEL_TRACES_EXPORTER")
		}
		for _, e := range exporters {
			opts = append(opts, sdktrace.WithBatcher(e))
		}
		tp := sdktrace.NewTracerProvider(opts...)
		p.shutdown = append(p.shutdown, tp.Shutdown)
		p.tracer = tp.Tracer(scope)
	}
	if len(metrics) > 0 {
		opts := []sdkmetric.Option{sdkmetric.WithResource(res)}
		exporters, err := buildExporters(ctx, out, metrics, destination.metrics)
		if err != nil {
			return nil, errors.New("cannot configure OTEL_METRICS_EXPORTER")
		}
		for _, e := range exporters {
			opts = append(opts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(e)))
		}
		mp := sdkmetric.NewMeterProvider(opts...)
		p.shutdown = append(p.shutdown, mp.Shutdown)
		if err := p.instruments(mp.Meter(scope)); err != nil {
			return nil, err
		}
	}
	if len(logs) > 0 {
		opts := []sdklog.LoggerProviderOption{sdklog.WithResource(res)}
		exporters, err := buildExporters(ctx, out, logs, destination.logs)
		if err != nil {
			return nil, errors.New("cannot configure OTEL_LOGS_EXPORTER")
		}
		for _, e := range exporters {
			opts = append(opts, sdklog.WithProcessor(sdklog.NewBatchProcessor(e)))
		}
		lp := sdklog.NewLoggerProvider(opts...)
		p.shutdown = append(p.shutdown, lp.Shutdown)
		p.logger = lp.Logger(scope)
	}
	return p, nil
}

// Flush each provider even if another collector has stopped responding.
// The serving context is normally already canceled at this point.
func (p *Provider) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.flush(ctx)
}

func (p *Provider) flush(ctx context.Context) error {
	done := make(chan error, len(p.shutdown))
	for _, closeProvider := range p.shutdown {
		go func() { done <- closeProvider(ctx) }()
	}
	var err error
	for range p.shutdown {
		select {
		case e := <-done:
			err = errors.Join(err, e)
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		}
	}
	return err
}
