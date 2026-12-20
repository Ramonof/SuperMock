package runnerotel

import (
	"context"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/genproto/googleapis/rpc/code"
	grpcCodes "google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

type Provider struct {
	shutdown     []func(context.Context) error
	tracer       trace.Tracer
	logger       log.Logger
	httpDuration metric.Float64Histogram
	rpcDuration  metric.Float64Histogram
}

func (p *Provider) instruments(m metric.Meter) error {
	histogram := func(name string) (metric.Float64Histogram, error) {
		return m.Float64Histogram(name, metric.WithUnit("s"),
			metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10))
	}
	var err error
	p.httpDuration, err = histogram("http.server.request.duration")
	if err != nil {
		return err
	}
	p.rpcDuration, err = histogram("rpc.server.call.duration")
	return err
}

type Request struct {
	provider *Provider
	ctx      context.Context
	span     trace.Span
	started  time.Time
	attrs    []attribute.KeyValue
	duration metric.Float64Histogram
	message  string
}

func (p *Provider) start(ctx context.Context, service, name, message string, duration metric.Float64Histogram, attrs ...attribute.KeyValue) *Request {
	q := &Request{provider: p, ctx: ctx, started: time.Now(), duration: duration, message: message}
	q.attrs = append(attrs, attribute.String("supermock.service", service))
	if p.tracer != nil {
		q.ctx, q.span = p.tracer.Start(ctx, name, trace.WithTimestamp(q.started), trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(q.attrs...))
	}
	return q
}

// Keep labels bounded. Request paths, queries, headers and payloads can all
// contain secrets. Only read the W3C trace context for correlation.
func (p *Provider) HTTP(r *http.Request, service string) (*http.Request, *Request) {
	method := r.Method
	switch method {
	case "GET", "HEAD", "POST", "PUT", "DELETE", "CONNECT", "OPTIONS", "TRACE", "PATCH", "QUERY":
	default:
		method = "_OTHER"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	q := p.start(ctx, service, method, "HTTP request completed", p.httpDuration, attribute.String("http.request.method", method), attribute.String("url.scheme", scheme))
	return r.WithContext(q.ctx), q
}

func (q *Request) EndHTTP(status int, bytes int64) {
	q.end(attribute.Int("http.response.status_code", status), status == 0 || status >= 500, attribute.Int64("http.response.body.size", bytes))
}

// RPC accepts only a descriptor-backed method name or the _OTHER fallback.
func (p *Provider) RPC(ctx context.Context, service, method string) (context.Context, *Request) {
	carrier := propagation.MapCarrier{}
	for _, key := range []string{"traceparent", "tracestate"} {
		if values := metadata.ValueFromIncomingContext(ctx, key); len(values) == 1 {
			carrier.Set(key, values[0])
		}
	}
	ctx = propagation.TraceContext{}.Extract(ctx, carrier)
	q := p.start(ctx, service, method, "gRPC request completed", p.rpcDuration, attribute.String("rpc.system.name", "grpc"), attribute.String("rpc.method", method))
	return q.ctx, q
}

func (q *Request) EndRPC(status grpcCodes.Code, bytes int) {
	name, ok := code.Code_name[int32(status)]
	if !ok {
		status = grpcCodes.Unknown
		name = "UNKNOWN"
	}
	failed := false
	switch status {
	case grpcCodes.Unknown, grpcCodes.DeadlineExceeded, grpcCodes.Unimplemented, grpcCodes.Internal, grpcCodes.Unavailable, grpcCodes.DataLoss:
		failed = true
		typ := attribute.String("error.type", name)
		q.attrs = append(q.attrs, typ)
		if q.span != nil {
			q.span.SetAttributes(typ)
		}
	}
	q.end(attribute.String("rpc.status_code", name), failed, attribute.Int("supermock.rpc.response.bytes", bytes))
}

func (q *Request) end(status attribute.KeyValue, failed bool, size attribute.KeyValue) {
	now := time.Now()
	elapsed := now.Sub(q.started).Seconds()
	q.attrs = append(q.attrs, status)
	if q.duration != nil {
		q.duration.Record(q.ctx, elapsed, metric.WithAttributes(q.attrs...))
	}
	if q.span != nil {
		q.span.SetAttributes(status, size)
		if failed {
			q.span.SetStatus(codes.Error, "")
		}
		defer q.span.End(trace.WithTimestamp(now))
	}
	if q.provider.logger != nil {
		var record log.Record
		record.SetTimestamp(now)
		record.SetSeverity(log.SeverityInfo)
		if failed {
			record.SetSeverity(log.SeverityError)
		}
		record.SetBody(log.StringValue(q.message))
		for _, a := range append(q.attrs, size) {
			switch a.Value.Type() {
			case attribute.INT64:
				record.AddAttributes(log.Int64(string(a.Key), a.Value.AsInt64()))
			case attribute.STRING:
				record.AddAttributes(log.String(string(a.Key), a.Value.AsString()))
			}
		}
		record.AddAttributes(log.Float64("duration_seconds", elapsed))
		q.provider.logger.Emit(q.ctx, record)
	}
}
