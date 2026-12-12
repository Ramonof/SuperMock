package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"SuperStub/internal/storage"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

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

	return grpc.NewClient("passthrough:///"+net.JoinHostPort(base.Hostname(), port), grpc.WithTransportCredentials(transport))
}

type grpcSchema struct {
	methods map[string]protoreflect.MethodDescriptor
	types   *dynamicpb.Types
}

func loadGRPCSchema(path string) (grpcSchema, error) {
	file, err := os.Open(path)
	if err != nil {
		return grpcSchema{}, err
	}
	defer file.Close()
	const maxDescriptor = 16 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxDescriptor+1))
	if err != nil {
		return grpcSchema{}, err
	}
	var set descriptorpb.FileDescriptorSet
	if len(data) > maxDescriptor || proto.Unmarshal(data, &set) != nil || len(set.File) == 0 {
		return grpcSchema{}, errors.New("expected a protobuf FileDescriptorSet (16 MiB maximum)")
	}
	files, err := protodesc.NewFiles(&set)
	if err != nil {
		return grpcSchema{}, fmt.Errorf("load gRPC descriptor set: %w", err)
	}
	methods := map[string]protoreflect.MethodDescriptor{}
	files.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		for i := 0; i < f.Services().Len(); i++ {
			svc := f.Services().Get(i)
			for j := 0; j < svc.Methods().Len(); j++ {
				m := svc.Methods().Get(j)
				methods["/"+string(svc.FullName())+"/"+string(m.Name())] = m
			}
		}
		return true
	})
	if len(methods) == 0 {
		return grpcSchema{}, errors.New("no RPC methods in descriptor set")
	}
	return grpcSchema{methods: methods, types: dynamicpb.NewTypes(files)}, nil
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
	server := grpc.NewServer(grpc.UnknownServiceHandler(recorder.handle))
	result.serve = func(ctx context.Context, listener net.Listener) error {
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
	return result, nil
}

type grpcProxy struct {
	grpcSchema
	conn        *grpc.ClientConn
	sink        mappingSink
	disposition string
	stderr      io.Writer
}

func (p grpcProxy) handle(_ any, stream grpc.ServerStream) error {
	path, _ := grpc.MethodFromServerStream(stream)
	m := p.methods[path]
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
	err := p.conn.Invoke(ctx, path, req, response, grpc.Header(&headers), grpc.Trailer(&trailers))
	if h := grpcApplicationMetadata(headers); len(h) > 0 {
		if e := stream.SetHeader(h); e != nil {
			return e
		}
	}
	trailers = grpcApplicationMetadata(trailers)
	trailers.Delete("x-supermock-recording")
	stream.SetTrailer(trailers)
	if err != nil {
		return err
	}
	outcome := "forwarded"
	if p.sink != nil {
		body, err := (protojson.MarshalOptions{Resolver: p.types}).Marshal(response)
		if err != nil {
			return status.Error(codes.Internal, "cannot encode upstream response")
		}
		path := string(m.FullName())
		name := "Recorded " + path
		data, err := json.Marshal(map[string]string{"name": name, "path": path, "response_body": string(body)})
		if err == nil {
			err = p.sink(stream.Context(), name, data)
		}
		outcome = p.disposition
		if errors.Is(err, storage.ErrConflict) {
			outcome = "conflict"
		} else if err != nil {
			fmt.Fprintln(p.stderr, "Could not save gRPC recording:", err)
			return status.Error(codes.Internal, "upstream replied but the recording could not be saved")
		}
	}
	stream.SetTrailer(metadata.Pairs("x-supermock-recording", outcome))
	return stream.SendMsg(response)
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
