package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"google.golang.org/protobuf/types/dynamicpb"
)

// gRPC maps both transport failures and application errors to status codes.
// Only a completed response from the upstream can become an error stub.
type upstreamTrailers struct{}
type trailerSeenKey struct{}

func (upstreamTrailers) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context { return ctx }
func (upstreamTrailers) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context {
	return ctx
}
func (upstreamTrailers) HandleConn(context.Context, stats.ConnStats) {}
func (upstreamTrailers) HandleRPC(ctx context.Context, event stats.RPCStats) {
	if _, ok := event.(*stats.InTrailer); ok {
		if seen, _ := ctx.Value(trailerSeenKey{}).(*atomic.Bool); seen != nil {
			seen.Store(true)
		}
	}
}

func (o options) grpcUpstream() (*grpc.ClientConn, error) {
	base, err := url.Parse(o.target.URL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Hostname() == "" || base.User != nil ||
		(base.EscapedPath() != "" && base.EscapedPath() != "/") || base.ForceQuery || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("expected an HTTP(S) gRPC origin")
	}
	cfg, err := o.target.TLSConfig(base.Scheme)
	if err != nil {
		return nil, err
	}
	var transport credentials.TransportCredentials = insecure.NewCredentials()
	port := base.Port()
	if base.Scheme == "https" {
		transport = credentials.NewTLS(cfg)
		if port == "" {
			port = "443"
		}
	} else if port == "" {
		port = "80"
	}

	return grpc.NewClient("passthrough:///"+net.JoinHostPort(base.Hostname(), port), grpc.WithTransportCredentials(transport), grpc.WithStatsHandler(upstreamTrailers{}))
}

func loadGRPCSchema(path string) (*grpcschema.Schema, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, grpcschema.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	return grpcschema.Parse(data)
}

func (o options) grpcRecorder(stderr io.Writer) (recorderServer, error) {
	var result recorderServer
	schema, err := loadGRPCSchema(o.descriptor)
	if err != nil {
		return result, err
	}
	var sink mappingSink
	disposition := "created"
	if !o.forwardOnly {
		sink, err = o.sink()
		if err != nil {
			return result, err
		}
		if o.requests > 0 || o.bytes > 0 {
			// The gRPC management endpoint accepts one stub per POST.
			b := &recordingBatch{limits: o.batchLimits, sink: sink}
			o.control.register(b)
			sink, result.flush = b.add, b.flush
			disposition = "accepted"
		}
	}
	conn, err := o.grpcUpstream()
	if err != nil {
		return result, err
	}
	result.close = conn.Close

	recorder := grpcProxy{schema, conn, sink, disposition, stderr}
	result.serve = grpcListener(o.loggedRPC(recorder.handle))
	return result, nil
}

func grpcListener(handle grpc.StreamHandler) func(context.Context, net.Listener) error {
	return func(ctx context.Context, listener net.Listener) error {
		server := grpc.NewServer(grpc.UnknownServiceHandler(handle))
		stopped := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			defer close(stopped)
			timer := time.AfterFunc(time.Minute, server.Stop)
			defer timer.Stop()
			server.GracefulStop()
		})
		err := server.Serve(listener)
		if !stop() {
			<-stopped
		}
		if errors.Is(err, grpc.ErrServerStopped) && ctx.Err() != nil {
			return nil
		}
		return err
	}
}

type grpcProxy struct {
	*grpcschema.Schema
	conn        *grpc.ClientConn
	sink        mappingSink
	disposition string
	stderr      io.Writer
}

func (p grpcProxy) handle(_ any, stream grpc.ServerStream) error {
	path, _ := grpc.MethodFromServerStream(stream)
	m := p.Methods[path]
	if m == nil || m.IsStreamingClient() || m.IsStreamingServer() {
		return status.Error(codes.Unimplemented, "expected a unary RPC from the configured descriptor")
	}
	incoming, _ := metadata.FromIncomingContext(stream.Context())
	if len(incoming.Get("x-supermock-recorder-hop")) != 0 {
		return status.Error(codes.FailedPrecondition, "recording loop")
	}
	req := dynamicpb.NewMessage(m.Input())
	if err := stream.RecvMsg(req); err != nil {
		return err
	}
	md := grpcApplicationMetadata(incoming)
	for _, key := range []string{"authorization", "cookie", "proxy-authorization", "forwarded", "x-real-ip"} {
		md.Delete(key)
	}
	for k := range md {
		if strings.HasPrefix(k, "x-forwarded-") {
			md.Delete(k)
		}
	}
	md.Set("x-supermock-recorder-hop", "1")
	ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(stream.Context(), md), 20*time.Second)
	defer cancel()
	var headers, trailers metadata.MD
	response := dynamicpb.NewMessage(m.Output())
	var seen atomic.Bool
	ctx = context.WithValue(ctx, trailerSeenKey{}, &seen)
	rpcErr := p.conn.Invoke(ctx, path, req, response, grpc.Header(&headers), grpc.Trailer(&trailers))
	if h := grpcApplicationMetadata(headers); len(h) > 0 {
		if e := stream.SetHeader(h); e != nil {
			return e
		}
	}
	trailers = grpcApplicationMetadata(trailers)
	trailers.Delete("x-supermock-recording")
	stream.SetTrailer(trailers)
	if rpcErr != nil && (!seen.Load() || ctx.Err() != nil) {
		return rpcErr
	}
	outcome := "forwarded"
	if p.sink != nil {
		var err error
		outcome, err = p.saveCall(stream.Context(), m, req, response, rpcErr)
		if err != nil {
			fmt.Fprintln(p.stderr, "Could not save gRPC recording:", err)
			return status.Error(codes.Internal, "upstream replied but the recording could not be saved")
		}
	}
	stream.SetTrailer(metadata.Pairs("x-supermock-recording", outcome))
	if rpcErr != nil {
		return rpcErr
	}
	return stream.SendMsg(response)
}

type grpcRecording struct {
	RequestMatcher *models.GrpcRequestMatcher `json:"request_matcher"`
	Name           string                     `json:"name"`
	Path           string                     `json:"path"`
	ResponseBody   string                     `json:"response_body,omitempty"`
	StatusCode     int                        `json:"status_code,omitempty"`
	StatusReason   string                     `json:"status_reason,omitempty"`
}

func (p grpcProxy) saveCall(ctx context.Context, m protoreflect.MethodDescriptor, request, response proto.Message, rpcErr error) (string, error) {
	path := string(m.FullName())
	encoder := protojson.MarshalOptions{Resolver: p.Types}
	message, err := encoder.Marshal(request)
	if err != nil {
		return "", err
	}
	matcher, err := models.NewRecordedGrpcMatcher(message)
	if err != nil {
		return "", err
	}
	identity, err := json.Marshal(matcher)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(identity)
	stub := grpcRecording{Name: fmt.Sprintf("Recorded %s [%x]", path, hash[:16]), Path: path, RequestMatcher: matcher}
	if rpcErr == nil {
		body, err := encoder.Marshal(response)
		if err != nil {
			return "", err
		}
		stub.ResponseBody = string(body)
	} else {
		st := status.Convert(rpcErr)
		stub.StatusCode, stub.StatusReason = int(st.Code()), st.Message()
		if stub.StatusCode > 16 || strings.TrimSpace(stub.StatusReason) == "" || strings.ContainsRune(stub.StatusReason, 0) {
			return "skipped", nil
		}
	}
	data, err := json.Marshal(stub)
	if err == nil {
		err = p.sink(ctx, stub.Name, data)
	}
	if errors.Is(err, storage.ErrConflict) {
		return "conflict", nil
	}
	return p.disposition, err
}

func grpcApplicationMetadata(md metadata.MD) metadata.MD {
	clean := md.Copy()
	for k := range clean {
		if strings.HasPrefix(k, ":") || strings.HasPrefix(k, "grpc-") || k == "content-type" || k == "user-agent" || k == "te" {
			clean.Delete(k)
		}
	}
	return clean
}
