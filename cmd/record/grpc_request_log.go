package main

import (
	"context"
	"strings"
	"time"

	"SuperStub/internal/runnerotel"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Both Runner handlers reject streaming methods before reading a message.
type loggedUnaryStream struct {
	grpc.ServerStream
	ctx               context.Context
	full              bool
	request, response any
	responseSize      int
}

func (s *loggedUnaryStream) Context() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return s.ServerStream.Context()
}

func logProto(msg proto.Message, size int) any {
	if size > logBodyLimit {
		return omitted
	}
	data, err := protojson.Marshal(msg)
	if err != nil || len(data) > logBodyLimit {
		return omitted
	}
	return logJSON(data)
}

func (s *loggedUnaryStream) RecvMsg(m any) error {
	err := s.ServerStream.RecvMsg(m)
	if msg, ok := m.(proto.Message); err == nil && ok && s.full {
		s.request = logProto(msg, proto.Size(msg))
	}
	return err
}

func (s *loggedUnaryStream) SendMsg(m any) error {
	if err := s.ServerStream.SendMsg(m); err != nil {
		return err
	}
	if msg, ok := m.(proto.Message); ok {
		s.responseSize = proto.Size(msg)
		if s.full {
			s.response = logProto(msg, s.responseSize)
		}
	}
	return nil
}

func (o options) loggedRPC(next grpc.StreamHandler) grpc.StreamHandler {
	l := o.requestLog
	if !l.enabled() && o.telemetry == nil {
		return next
	}
	return func(server any, stream grpc.ServerStream) error {
		start := time.Now()
		method, _ := grpc.MethodFromServerStream(stream)
		observed := &loggedUnaryStream{ServerStream: stream, full: l.level == "full"}
		var call *runnerotel.Request
		if o.telemetry != nil && o.grpcPlayback != nil {
			name := "_OTHER"
			if snap := o.grpcPlayback.current.Load(); snap != nil && snap.schema.Methods[method] != nil {
				name = strings.TrimPrefix(method, "/")
			}
			observed.ctx, call = o.telemetry.RPC(stream.Context(), o.name, name)
		}
		err := next(server, observed)
		if call != nil {
			call.EndRPC(status.Code(err), observed.responseSize)
		}
		if !l.enabled() {
			return err
		}
		fields := map[string]any{"service": o.name, "protocol": "grpc", "method": method, "status": status.Code(err).String(), "response_bytes": observed.responseSize}
		if observed.full {
			incoming, _ := metadata.FromIncomingContext(stream.Context())
			fields["request_metadata"] = logValues(incoming, true)
			fields["request_body"] = observed.request
			fields["response_body"] = observed.response
		}
		l.emit(start, fields)
		return err
	}
}
