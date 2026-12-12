package grpc

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"github.com/gorilla/mux"
	grpcclient "google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

type sourceLister interface {
	ProjectProtoSources(context.Context, int) ([]models.GrpcProto, error)
	grpcschema.Reader
}

func (service *Grpc) Methods(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || id < 1 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	sources, ok := service.protoSaver.(sourceLister)
	if !ok {
		http.Error(w, "schema storage unavailable", 500)
		return
	}
	records, err := sources.ProjectProtoSources(r.Context(), id)
	if err != nil {
		http.Error(w, "cannot list project schemas", 500)
		return
	}
	methods := []string{}
	for _, record := range records {
		schema, err := grpcschema.Load(r.Context(), record, sources)
		if err != nil {
			http.Error(w, "cannot read project schema", 500)
			return
		}
		for _, method := range schema.Methods {
			if !method.IsStreamingClient() && !method.IsStreamingServer() {
				methods = append(methods, string(method.FullName()))
			}
		}
	}
	sort.Strings(methods)
	writeJSON(w, methods)
}

type testCall struct {
	Method   string              `json:"method"`
	Body     json.RawMessage     `json:"body"`
	Metadata map[string][]string `json:"metadata"`
}

type testReply struct {
	Code   int             `json:"code"`
	Reason string          `json:"reason,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
}

func callMetadata(id int, headers map[string][]string) (metadata.MD, error) {
	md := metadata.Pairs("x-project-id", strconv.Itoa(id))
	for raw, values := range headers {
		key := strings.ToLower(raw)
		if key == "" || key == "x-project-id" || key == "content-type" || key == "te" || key == "user-agent" || strings.HasPrefix(key, "grpc-") || strings.Trim(key, "abcdefghijklmnopqrstuvwxyz0123456789-_.") != "" {
			return nil, errors.New("invalid or reserved metadata name")
		}
		for _, value := range values {
			if strings.HasSuffix(key, "-bin") {
				data, err := base64.StdEncoding.DecodeString(value)
				if err != nil {
					return nil, errors.New("binary metadata must be base64 encoded")
				}
				value = string(data)
			} else if strings.IndexFunc(value, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
				return nil, errors.New("metadata must contain printable ASCII")
			}
			md.Append(key, value)
		}
	}
	return md, nil
}

func (service *Grpc) Requester(port int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(mux.Vars(r)["project_id"])
		if err != nil || id < 1 {
			http.Error(w, "invalid project ID", 400)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil {
			var sizeErr *http.MaxBytesError
			if errors.As(err, &sizeErr) {
				http.Error(w, "request exceeds 4 MiB", 413)
			} else {
				http.Error(w, "cannot read request", 400)
			}
			return
		}
		var call testCall
		if err := json.Unmarshal(data, &call); err != nil {
			http.Error(w, "invalid request JSON", 400)
			return
		}
		md, err := callMetadata(id, call.Metadata)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		schema, rpc := service.unaryMethod(ctx, w, id, call.Method)
		if rpc == nil {
			return
		}
		req, res := dynamicpb.NewMessage(rpc.Input()), dynamicpb.NewMessage(rpc.Output())
		if len(call.Body) > 0 {
			if err := (protojson.UnmarshalOptions{Resolver: schema.Types}).Unmarshal(call.Body, req); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		} else if err := proto.CheckInitialized(req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		conn, err := grpcclient.NewClient("passthrough:///127.0.0.1:"+strconv.Itoa(port), grpcclient.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			http.Error(w, "cannot open gRPC client", 500)
			return
		}
		defer conn.Close()
		err = conn.Invoke(metadata.NewOutgoingContext(ctx, md), "/"+string(rpc.Parent().FullName())+"/"+string(rpc.Name()), req, res)
		if err != nil {
			s := status.Convert(err)
			writeJSON(w, testReply{Code: int(s.Code()), Reason: s.Message()})
			return
		}
		body, err := (protojson.MarshalOptions{Resolver: schema.Types}).Marshal(res)
		if err != nil {
			http.Error(w, "cannot encode RPC response", 500)
			return
		}
		writeJSON(w, testReply{Body: body})
	}
}

func (service *Grpc) unaryMethod(ctx context.Context, w http.ResponseWriter, id int, name string) (*grpcschema.Schema, protoreflect.MethodDescriptor) {
	method := protoreflect.FullName(name)
	if !method.IsValid() || method.Parent() == "" {
		http.Error(w, "expected Service.Method with optional package", 400)
		return nil, nil
	}
	record, err := service.protoSaver.GetProtoByNameInProject(ctx, id, string(method.Parent().Parent()))
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "unknown project method", 404)
		return nil, nil
	}
	if err != nil {
		http.Error(w, "cannot load project schema", 500)
		return nil, nil
	}
	reader, _ := service.protoSaver.(grpcschema.Reader)
	schema, err := grpcschema.Load(ctx, record, reader)
	if err != nil {
		http.Error(w, "cannot read project schema", 500)
		return nil, nil
	}
	path := "/" + string(method.Parent()) + "/" + string(method.Name())
	rpc := schema.Methods[path]
	if rpc == nil {
		http.Error(w, "unknown project method", 404)
		return nil, nil
	}
	if rpc.IsStreamingClient() || rpc.IsStreamingServer() {
		http.Error(w, "only unary methods are supported", 400)
		return nil, nil
	}
	return schema, rpc
}

func (service *Grpc) Examples(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id, err := strconv.Atoi(params["project_id"])
	if err != nil || id < 1 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	schema, rpc := service.unaryMethod(r.Context(), w, id, params["method"])
	if rpc == nil {
		return
	}
	request, err := schema.Example(rpc.Input())
	if err != nil {
		http.Error(w, "cannot generate request example: "+err.Error(), 422)
		return
	}
	response, err := schema.Example(rpc.Output())
	if err != nil {
		http.Error(w, "cannot generate response example: "+err.Error(), 422)
		return
	}
	writeJSON(w, map[string]json.RawMessage{"request": request, "response": response})
}
