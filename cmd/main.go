package app

import (
	"SuperStub/internal/config"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/dynamic"
	g "SuperStub/internal/services/grpc"
	"SuperStub/internal/services/project"
	r "SuperStub/internal/services/rest"
	"SuperStub/internal/services/teams"
	"SuperStub/internal/storage/postgresql"
	"SuperStub/internal/utils"
	"context"
	"errors"
	"fmt"
	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

const (
	host     = "localhost"
	port     = 5432
	user     = "postgres_user"
	password = "postgres_password"
	dbname   = "postgres_db"
)

const (
	envLocal = "local"
	envDev   = "dev"
	envProd  = "prod"
)

func App() {
	cfg := config.MustLoad()
	if cfg.Auth.User == "" || cfg.Auth.Password == "" || len(cfg.Auth.JWTSecret) < 32 {
		panic("AUTH_USER, AUTH_PASSWORD, and AUTH_JWT_SECRET (at least 32 characters) must be configured")
	}
	utils.ConfigureAuth(cfg.Auth.User, cfg.Auth.Password, cfg.Auth.JWTSecret)

	logger := setupLogger(cfg.Env)

	storage := setupStorage(cfg)

	srvRest := startRestServer(storage, logger, cfg.GRPC.Port)
	srvGrpc := startGrpcServer(storage, logger, cfg.GRPC)

	gracefulShutdown(srvRest, srvGrpc, logger)
}

func gracefulShutdown(srv *http.Server, srvGrpc *grpc.Server, log *slog.Logger) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	<-stop

	err := srv.Shutdown(context.TODO())
	if err != nil {
		log.Error(err.Error())
		return
	}

	srvGrpc.GracefulStop()

	log.Info("Gracefully stopped")
}

func startGrpcServer(storage *postgresql.Storage, log *slog.Logger, cfg config.GRPCConfig) *grpc.Server {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		log.Error("failed to listen", "error", err)
		panic(err)
	}

	return serveGrpcOn(lis, storage, log)
}

func serveGrpcOn(lis net.Listener, storage *postgresql.Storage, log *slog.Logger) *grpc.Server {
	newService := dynamic.NewService("dynamic.Service")
	protoCache := &protoDescriptorCache{}

	interceptor := grpc.UnknownServiceHandler(func(srv any, stream grpc.ServerStream) (rpcErr error) {
		log.Debug("UnknownServiceHandler called")

		sm, ok := grpc.MethodFromServerStream(stream)
		if !ok {
			return errors.New("failed to get stream method")
		}
		if sm != "" && sm[0] == '/' {
			sm = sm[1:]
		}
		service, method, err := parseRPCMethod(sm)
		if err != nil {
			return status.Error(codes.Unimplemented, "malformed RPC method")
		}
		protoName := string(protoreflect.FullName(service).Parent())
		log.Info(fmt.Sprintf("service: %s, method: %s, proto: %s", service, method, protoName))

		entry := grpcJournalEntry{path: "/" + service + "/" + method}
		defer func() { entry.record(stream.Context(), storage, log, rpcErr) }()
		protoRecord, err := getProtoForRPC(stream.Context(), storage, protoName)
		if err != nil {
			entry.project, _ = grpcProjectID(stream.Context())
			log.Error("Failed to load proto definition", "error", err)
			return status.Error(codes.NotFound, "proto service is unavailable or ambiguous; provide x-project-id metadata")
		}
		entry.project = protoRecord.ProjectId
		schema, err := protoCache.get(stream.Context(), protoRecord, storage)
		if err != nil {
			log.Error("Failed to parse proto files", "error", err)
			return status.Error(codes.Internal, "failed to load proto descriptor")
		}
		methodFd := schema.Methods["/"+service+"/"+method]
		if methodFd == nil {
			return status.Error(codes.Unimplemented, "unknown RPC method")
		}
		messageRq := dynamicpb.NewMessage(methodFd.Input())
		messageRs := dynamicpb.NewMessage(methodFd.Output())

		if methodFd.IsStreamingClient() || methodFd.IsStreamingServer() {
			return status.Error(codes.Unimplemented, "streaming RPC methods are not supported")
		}

		if err := stream.RecvMsg(messageRq); err != nil {
			return err
		}

		entry.input, entry.encoder = messageRq, protojson.MarshalOptions{Resolver: schema.Types}
		stubs, err := storage.GrpcStubsForMethod(stream.Context(), protoRecord.ProjectId, fmt.Sprintf("%s.%s", service, method))
		if err != nil {
			log.Error("Failed to get grpc stub", "error", err)
			return err
		}
		stub, err := matchGrpcRequest(stubs, messageRq, entry.encoder)
		if err != nil {
			return err
		}
		entry.stub = stub.ID
		if stub.StatusCode != 0 {
			return status.Error(codes.Code(stub.StatusCode), stub.StatusReason)
		}
		if err := populateGrpcResponse(stream.Context(), entry.path, stub, messageRq, messageRs, schema.Types); err != nil {
			log.Error("failed to produce gRPC response", "error", err)
			return err
		}

		err = stream.SendMsg(messageRs)
		if err != nil {
			return err
		}

		return nil
	})

	s := dynamic.NewServer([]*dynamic.Service{newService}, interceptor)
	log.Info("Starting grpc server listening at " + lis.Addr().String())
	go func() {
		if err := s.Serve(lis); err != nil {
			log.Error("gRPC server stopped", "error", err)
		}
	}()
	return s
}

type rpcProtoProvider interface {
	GetProtoByName(context.Context, string) (models.GrpcProto, error)
	GetProtoByNameInProject(context.Context, int, string) (models.GrpcProto, error)
}

func getProtoForRPC(ctx context.Context, storage rpcProtoProvider, serviceName string) (models.GrpcProto, error) {
	projectID, err := grpcProjectID(ctx)
	if err != nil {
		return models.GrpcProto{}, err
	}
	if projectID != 0 {
		return storage.GetProtoByNameInProject(ctx, projectID, serviceName)
	}
	return storage.GetProtoByName(ctx, serviceName)
}

func grpcProjectID(ctx context.Context) (int, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	ids := md.Get("x-project-id")
	if len(ids) == 0 {
		return 0, nil
	}
	id, err := strconv.Atoi(ids[0])
	if err != nil || id < 1 {
		return 0, errors.New("invalid x-project-id metadata")
	}
	return id, nil
}

func parseRPCMethod(fullMethod string) (service, method string, err error) {
	fullMethod = strings.TrimPrefix(fullMethod, "/")
	service, method, ok := strings.Cut(fullMethod, "/")
	if !ok || service == "" || method == "" || strings.Contains(method, "/") {
		return "", "", errors.New("invalid gRPC method path")
	}
	return service, method, nil
}

type MyServer struct {
	r *mux.Router
}

func (s *MyServer) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	fmt.Println("fasda")
	if origin := req.Header.Get("Origin"); origin != "" {
		rw.Header().Set("Access-Control-Allow-Origin", origin)
		rw.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE")
		rw.Header().Set("Access-Control-Allow-Headers",
			"Accept, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization")
	}

	if req.Method == "OPTIONS" {
		return
	}

	s.r.ServeHTTP(rw, req)
}

func startRestServer(storage *postgresql.Storage, log *slog.Logger, grpcPort int) *http.Server {
	router := setupRouter(storage, log, grpcPort)

	srv := newRESTHTTPServer(router)

	go func() {
		log.Info("Starting server on http://" + srv.Addr)
		err := srv.ListenAndServe()
		if err != nil {
			panic(err)
		}
	}()
	return srv
}

func setupRouter(storage *postgresql.Storage, log *slog.Logger, grpcPort int) *mux.Router {
	projectService := project.New(nil, storage, storage, storage, storage)
	restService := r.New(nil, storage, storage, storage, storage)
	grpcService := g.New(nil, storage, storage, storage, storage, storage)

	router := mux.NewRouter()
	router.Use(CORSMiddleware(log))
	router.Use(ContentTypeMiddleware())
	router.HandleFunc("/api/v1/login", utils.Authenticate).Methods("POST", "OPTIONS")
	router.HandleFunc("/api/v1/validate-token", utils.ValidateToken).Methods("GET", "OPTIONS")

	router.HandleFunc("/api/v1/public/openapi/{project_id}", restService.PublicOpenAPIDocumentation).Methods("GET", "HEAD")
	subRouter := router.PathPrefix("/api/v1").Subrouter()
	stubsSubRouter := router.PathPrefix("").Subrouter()
	subRouter.Use(utils.AuthMiddleware)

	teams.Register(subRouter, storage)
	restService.RegisterSourceAccess(subRouter)
	subRouter.Handle("/projects/{project_id}/settings/certificate", utils.AdminOnly(http.HandlerFunc(restService.TemplateSigningSettings))).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/jwt-settings", utils.AdminOnly(http.HandlerFunc(restService.MockJWTSettings))).Methods("GET", "OPTIONS")
	subRouter.Handle("/database-connections", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseConnections))).Methods("GET", "POST", "OPTIONS")
	subRouter.Handle("/database-connections/test", utils.AdminOnly(http.HandlerFunc(restService.TestDatabaseConnection))).Methods("POST", "OPTIONS")
	subRouter.Handle("/database-connections/{connection_id}", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseConnections))).Methods("GET", "PUT", "PATCH", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects", projectService.GetAll).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}", projectService.GetById).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects", projectService.Create).Methods("POST", "OPTIONS")

	subRouter.HandleFunc("/projects/{project_id}/stub", restService.GetAllRestStubs).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub-requests", restService.GetRestRequestLogs).Methods("GET", "POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/audit-events", restService.GetStubAuditEvents).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/versions", restService.GetProjectVersions).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/versions/{version_id}", restService.GetProjectVersions).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/versions/{version_id}/restore", restService.RestoreVersion).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub-requests", restService.ResetRestRequestLogs).Methods("DELETE")
	subRouter.HandleFunc("/projects/{project_id}/stub-requests/remove", restService.DeleteFilteredRestRequests).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/journal-settings", restService.ManageJournalCapture).Methods("GET", "PUT", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub-requests/{request_id}/convert", restService.ConvertGraphQLRequest).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub-requests/{request_id}", restService.GetRestRequest).Methods("GET")
	subRouter.HandleFunc("/projects/{project_id}/stub-requests/{request_id}", restService.DeleteRestRequest).Methods("DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/scenarios", restService.ManageRestScenarios).Methods("GET", "PUT", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/openapi-git", restService.ManageOpenAPIGit).Methods("GET", "PUT", "DELETE", "POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/openapi-contract", restService.ManageOpenAPIContract).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/chaos", restService.ManageChaos).Methods("GET", "PUT", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/delay-distribution", restService.ManageProjectDelay).Methods("GET", "PUT", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/rate-limits", restService.ManageRateLimits).Methods("GET", "POST", "PUT", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/rate-limits/{name}", restService.ManageRateLimits).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/graphql-schema", restService.ManageGraphQLSchema).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseSources))).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseSources))).Methods("POST", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}/preview", utils.AdminOnly(http.HandlerFunc(restService.PreviewDatabaseSource))).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}/shares", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseSourceShares))).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}/shares/{recipient_id}", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseSourceShares))).Methods("PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/shared-database-sources", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseSourceShares))).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/shared-database-sources/{owner_id}/{name}/preview", utils.AdminOnly(http.HandlerFunc(restService.PreviewDatabaseSource))).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/csv-sources", restService.ManageCSVSources).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/csv-sources/{name}", restService.ManageCSVSources).Methods("GET", "POST", "PUT", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/csv-sources/{name}/shares", restService.ManageCSVSourceShares).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/csv-sources/{name}/shares/{recipient_id}", restService.ManageCSVSourceShares).Methods("PUT", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/shared-csv-sources", restService.ManageCSVSourceShares).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/scenarios/reset", restService.ManageRestScenarios).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/openapi", restService.ExportOpenAPI).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/openapi", restService.ImportOpenAPI).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/har", restService.ImportHAR).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/recording", restService.ManageProxyRecording).Methods("GET", "POST", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/wiremock", restService.ImportWireMock).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/wiremock", restService.ExportWireMock).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/postman", restService.ImportPostman).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/mountebank", restService.ImportMountebank).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub/{id}", restService.GetRestStubById).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub", restService.CreateRestStub).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub/{id}", restService.UpdateRestStub).Methods("PUT", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/stub/{id}", restService.DeleteRestStub).Methods("DELETE", "OPTIONS")

	//subRouter.HandleFunc("/projects/{project_id}/{path}", restService.ServeStub).Methods("GET")

	subRouter.HandleFunc("/projects/{project_id}/grpc/upload-proto", grpcService.UploadProto).Methods("POST")
	subRouter.HandleFunc("/projects/{project_id}/grpc/descriptor-set", grpcService.UploadDescriptor).Methods("PUT", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/grpc/methods", grpcService.Methods).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/grpc/methods/{method}/descriptor", grpcService.MethodDescriptorSet).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/grpc/methods/{method}/examples", grpcService.Examples).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/grpc/request", grpcService.Requester(grpcPort)).Methods("POST", "OPTIONS")

	subRouter.HandleFunc("/projects/{project_id}/grpc/stub", grpcService.GetAllGrpcStubs).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/grpc/stub/{id}", grpcService.GetGrpcStubById).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects/{project_id}/grpc/stub", grpcService.CreateGrpcStub).Methods("POST")
	subRouter.HandleFunc("/projects/{project_id}/grpc/stub/{id}", grpcService.UpdateGrpcStub).Methods("PUT")
	subRouter.HandleFunc("/projects/{project_id}/grpc/stub/{id}", grpcService.DeleteGrpcStub).Methods("DELETE")

	//TODO post, etc...
	//stubsSubRouter.HandleFunc("/projects/{project_id}/{path}", restService.ServeStub)
	stubsSubRouter.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		restService.ServeStub(w, r)
	})
	return router
}

func CORSMiddleware(log *slog.Logger) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if origin := r.Header.Get("Origin"); origin != "" {
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, PATCH, DELETE")
				w.Header().Set("Access-Control-Allow-Headers",
					"Accept, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization")
				log.Debug(origin)
			}
			if r.Method == "OPTIONS" {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func ContentTypeMiddleware() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			next.ServeHTTP(w, r)
		})
	}
}

func setupStorage(cfg *config.Config) *postgresql.Storage {
	dbCfg := cfg.DB
	psqlInfo := fmt.Sprintf("host=%s port=%d user=%s "+
		"password=%s dbname=%s sslmode=disable",
		dbCfg.Host, dbCfg.Port, dbCfg.User, dbCfg.Password, dbCfg.Dbname)
	storage, err := postgresql.New(psqlInfo)
	if err != nil {
		panic(err)
	}
	return storage
}

func setupLogger(env string) *slog.Logger {
	var log *slog.Logger

	switch env {
	case envLocal:
		log = slog.New(
			slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}),
		)
	case envDev:
		log = slog.New(
			slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}),
		)
	case envProd:
		log = slog.New(
			slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}),
		)
	}

	return log
}
