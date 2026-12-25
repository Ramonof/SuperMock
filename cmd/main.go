package app

import (
	"SuperStub/internal/config"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/dynamic"
	g "SuperStub/internal/services/grpc"
	"SuperStub/internal/services/project"
	r "SuperStub/internal/services/rest"
	"SuperStub/internal/services/teams"
	usersvc "SuperStub/internal/services/users"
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
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	envLocal = "local"
	envDev   = "dev"
	envProd  = "prod"
)

func App() {
	cfg := config.MustLoad()
	if strings.TrimSpace(cfg.Auth.User) == "" || len(cfg.Auth.User) > 80 || len(cfg.Auth.Password) < 12 || len(cfg.Auth.Password) > 72 || len(cfg.Auth.JWTSecret) < 32 {
		panic("AUTH_USER, AUTH_PASSWORD (12 to 72 bytes), and AUTH_JWT_SECRET (at least 32 characters) must be configured")
	}

	if cfg.LogRetentionDays < 0 || cfg.LogRetentionDays > 3650 {
		panic("LOG_RETENTION_DAYS must be between 0 and 3650")
	}
	logger := setupLogger(cfg.Env)

	storage := setupStorage(cfg)
	if err := storage.BootstrapAdmin(context.Background(), cfg.Auth.User, cfg.Auth.Password); err != nil {
		panic(err)
	}

	stopRetention := startRequestLogRetention(storage, cfg.LogRetentionDays, logger)
	srvRest := startRestServer(storage, logger, cfg.GRPC.Port, cfg.CORS.AllowedOrigins)
	srvGrpc := startGrpcServer(storage, logger, cfg.GRPC)

	signals, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	<-signals.Done()
	stop()
	stopRetention()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := shutdownServices(ctx, srvRest, srvGrpc, storage); err != nil {
		logger.Error("shutdown services", "error", err)
		return
	}
	logger.Info("Gracefully stopped")
}

func shutdownServices(ctx context.Context, srv *http.Server, srvGrpc *grpc.Server, storage io.Closer) error {
	grpcDone := make(chan struct{})
	go func() { srvGrpc.GracefulStop(); close(grpcDone) }()
	var shutdownErr error
	if err := srv.Shutdown(ctx); err != nil {
		shutdownErr = fmt.Errorf("shutdown HTTP server: %w", err)
		if closeErr := srv.Close(); closeErr != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("force close HTTP server: %w", closeErr))
		}
	}
	select {
	case <-grpcDone:
	case <-ctx.Done():
		srvGrpc.Stop()
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown gRPC server: %w", ctx.Err()))
	}
	if err := storage.Close(); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("close storage: %w", err))
	}
	return shutdownErr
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

		storage, err := grpcWorkspace(stream.Context(), storage)
		if err != nil {
			return status.Error(codes.NotFound, "project unavailable")
		}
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

func startRestServer(storage *postgresql.Storage, log *slog.Logger, grpcPort int, allowedOrigins []string) *http.Server {
	router := setupRouter(storage, log, grpcPort, allowedOrigins)

	srv := newRESTHTTPServer(router)

	go func() {
		log.Info("Starting server on http://" + srv.Addr)
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			panic(err)
		}
	}()
	return srv
}

func setupRouter(storage *postgresql.Storage, log *slog.Logger, grpcPort int, allowedOrigins []string) *mux.Router {
	router := mux.NewRouter()
	router.Use(CORSMiddleware(log, allowedOrigins))
	router.HandleFunc("/api/v1/login", utils.Authenticate).Methods("POST", "OPTIONS")
	usersvc.RegisterSSO(router, storage)
	usersvc.RegisterInvitations(router, storage)
	router.HandleFunc("/api/v1/validate-token", utils.ValidateToken).Methods("GET", "OPTIONS")

	return newWorkspaceHTTP(router, storage, grpcPort)
}

func registerWorkspaceAPI(subRouter *mux.Router, storage *postgresql.Storage, grpcPort int, restService *r.Rest) {
	projectService := project.New(storage, storage, storage)
	grpcService := g.New(nil, storage, storage, storage, storage, storage)
	userService := usersvc.New(storage)

	teams.Register(subRouter, storage)
	restService.RegisterGitKeys(subRouter)
	restService.RegisterSourceAccess(subRouter)
	subRouter.Handle("/projects/{project_id}/settings/certificate", utils.AdminOnly(http.HandlerFunc(restService.TemplateSigningSettings))).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/jwt-settings", utils.AdminOnly(http.HandlerFunc(restService.MockJWTSettings))).Methods("GET", "OPTIONS")
	subRouter.Handle("/database-connections", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseConnections))).Methods("GET", "POST", "OPTIONS")
	subRouter.Handle("/database-connections/test", utils.AdminOnly(http.HandlerFunc(restService.TestDatabaseConnection))).Methods("POST", "OPTIONS")
	subRouter.Handle("/database-connections/{connection_id}", utils.AdminOnly(http.HandlerFunc(restService.ManageDatabaseConnections))).Methods("GET", "PUT", "PATCH", "DELETE", "OPTIONS")
	subRouter.HandleFunc("/projects", projectService.GetAll).Methods("GET", "OPTIONS")
	subRouter.HandleFunc("/projects", projectService.Create).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/environments", project.CreateEnvironment(storage)).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/projects/from-wiremock", restService.CreateWireProject).Methods("POST", "OPTIONS")
	subRouter.HandleFunc("/users/{user_id}", userService.Profile).Methods("GET", "PUT", "OPTIONS")
	subRouter.Handle("/users/{user_id}", utils.AdminOnly(http.HandlerFunc(userService.Delete))).Methods("DELETE")
	subRouter.HandleFunc("/users/{user_id}/{collection:teams|apis|data-sources}", userService.Profile).Methods("GET", "OPTIONS")
	subRouter.Handle("/users", utils.AdminOnly(http.HandlerFunc(userService.List))).Methods("GET", "OPTIONS")
	subRouter.Handle("/users", utils.AdminOnly(http.HandlerFunc(userService.Create))).Methods("POST", "OPTIONS")

	projectHandler := func(handler http.HandlerFunc) http.Handler { return utils.ProjectAccess(storage, handler) }
	adminProjectHandler := func(handler http.HandlerFunc) http.Handler {
		return utils.ProjectAccess(storage, utils.AdminOnly(handler))
	}
	subRouter.Handle("/projects/{project_id}", projectHandler(projectService.GetById)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}", adminProjectHandler(projectService.Update)).Methods("PUT")
	subRouter.Handle("/projects/{project_id}", adminProjectHandler(project.DeleteMockAPI(storage))).Methods("DELETE")
	project.RegisterMockAPIDeletion(subRouter, storage)
	usersvc.RegisterProjectRoles(subRouter, storage)
	usersvc.RegisterOIDCLinks(subRouter, storage)
	usersvc.RegisterAPITokens(subRouter, storage)
	usersvc.RegisterOrganisation(subRouter, storage)
	usersvc.RegisterAuditDestination(subRouter, storage)
	subRouter.Handle("/projects/{project_id}/settings/mock-auth", projectHandler(restService.ManageMockAuth)).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/users/{user_id}", adminProjectHandler(userService.AddProjectMember)).Methods("PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/users/{user_id}", adminProjectHandler(userService.RemoveProjectMember)).Methods("DELETE", "OPTIONS")

	subRouter.Handle("/projects/{project_id}/stub", projectHandler(restService.GetAllRestStubs)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub-requests", utils.ProjectReadAccess(storage, http.HandlerFunc(restService.GetRestRequestLogs))).Methods("GET", "POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/audit-events", projectHandler(restService.GetStubAuditEvents)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/versions", projectHandler(restService.GetProjectVersions)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/versions/{version_id}", projectHandler(restService.GetProjectVersions)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/versions/{version_id}/restore", projectHandler(restService.RestoreVersion)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub-requests", projectHandler(restService.ResetRestRequestLogs)).Methods("DELETE")
	subRouter.Handle("/projects/{project_id}/stub-requests/remove", projectHandler(restService.DeleteFilteredRestRequests)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/journal-settings", projectHandler(restService.ManageJournalCapture)).Methods("GET", "PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub-requests/{request_id}/convert", projectHandler(restService.ConvertGraphQLRequest)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub-requests/{request_id}", projectHandler(restService.GetRestRequest)).Methods("GET")
	subRouter.Handle("/projects/{project_id}/stub-requests/{request_id}", projectHandler(restService.DeleteRestRequest)).Methods("DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/scenarios", projectHandler(restService.ManageRestScenarios)).Methods("GET", "PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/openapi-git", projectHandler(restService.ManageOpenAPIGit)).Methods("GET", "PUT", "DELETE", "POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/openapi-contract", projectHandler(restService.ManageOpenAPIContract)).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/chaos", projectHandler(restService.ManageChaos)).Methods("GET", "PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/delay-distribution", projectHandler(restService.ManageProjectDelay)).Methods("GET", "PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/rate-limits", projectHandler(restService.ManageRateLimits)).Methods("GET", "POST", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/rate-limits/{name}", projectHandler(restService.ManageRateLimits)).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/graphql-schema", projectHandler(restService.ManageGraphQLSchema)).Methods("GET", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources", projectHandler(restService.ManageDatabaseSources)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}", adminProjectHandler(restService.ManageDatabaseSources)).Methods("POST", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}/preview", adminProjectHandler(restService.PreviewDatabaseSource)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}/shares", adminProjectHandler(restService.ManageDatabaseSourceShares)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/database-sources/{name}/shares/{recipient_id}", adminProjectHandler(restService.ManageDatabaseSourceShares)).Methods("PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/shared-database-sources", projectHandler(restService.ManageDatabaseSourceShares)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/shared-database-sources/{owner_id}/{name}/preview", projectHandler(restService.PreviewDatabaseSource)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/csv-sources", projectHandler(restService.ManageCSVSources)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/csv-sources/{name}", projectHandler(restService.ManageCSVSources)).Methods("GET", "POST", "PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/csv-sources/{name}/shares", adminProjectHandler(restService.ManageCSVSourceShares)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/csv-sources/{name}/shares/{recipient_id}", adminProjectHandler(restService.ManageCSVSourceShares)).Methods("PUT", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/shared-csv-sources", projectHandler(restService.ManageCSVSourceShares)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/scenarios/reset", projectHandler(restService.ManageRestScenarios)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/openapi", projectHandler(restService.ExportOpenAPI)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/openapi", projectHandler(restService.ImportOpenAPI)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/har", projectHandler(restService.ImportHAR)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/recording", projectHandler(restService.ManageProxyRecording)).Methods("GET", "POST", "DELETE", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/wiremock", projectHandler(restService.ImportWireMock)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/wiremock/recordings", projectHandler(restService.RecordWireMock)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/wiremock", projectHandler(restService.ExportWireMock)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/wiremock", projectHandler(restService.ReplaceWireMock)).Methods("PUT")
	subRouter.Handle("/projects/{project_id}/postman", projectHandler(restService.ImportPostman)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/mountebank", projectHandler(restService.ImportMountebank)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub/{id}", projectHandler(restService.GetRestStubById)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub", projectHandler(restService.CreateRestStub)).Methods("POST", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub/{id}", projectHandler(restService.UpdateRestStub)).Methods("PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/stub/{id}", projectHandler(restService.DeleteRestStub)).Methods("DELETE", "OPTIONS")

	//subRouter.HandleFunc("/projects/{project_id}/{path}", restService.ServeStub).Methods("GET")

	subRouter.Handle("/projects/{project_id}/grpc/upload-proto", projectHandler(grpcService.UploadProto)).Methods("POST")
	subRouter.Handle("/projects/{project_id}/grpc/descriptor-set", projectHandler(grpcService.UploadDescriptor)).Methods("PUT", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/grpc/descriptor-set", projectHandler(grpcService.ProjectDescriptorSet)).Methods("GET")
	subRouter.Handle("/projects/{project_id}/grpc/methods", projectHandler(grpcService.Methods)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/grpc/methods/{method}/descriptor", projectHandler(grpcService.MethodDescriptorSet)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/grpc/methods/{method}/examples", projectHandler(grpcService.Examples)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/grpc/request", projectHandler(grpcService.Requester(grpcPort))).Methods("POST", "OPTIONS")

	subRouter.Handle("/projects/{project_id}/grpc/stub", projectHandler(grpcService.GetAllGrpcStubs)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/grpc/stub/{id}", projectHandler(grpcService.GetGrpcStubById)).Methods("GET", "OPTIONS")
	subRouter.Handle("/projects/{project_id}/grpc/stub", projectHandler(grpcService.CreateGrpcStub)).Methods("POST")
	subRouter.Handle("/projects/{project_id}/grpc/stub/{id}", projectHandler(grpcService.UpdateGrpcStub)).Methods("PUT")
	subRouter.Handle("/projects/{project_id}/grpc/stub/{id}", projectHandler(grpcService.DeleteGrpcStub)).Methods("DELETE")

}

func CORSMiddleware(log *slog.Logger, allowedOrigins []string) func(next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[strings.TrimSpace(origin)] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("Vary", "Origin")
			if origin := r.Header.Get("Origin"); origin != "" {
				if _, ok := allowed[origin]; ok {
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, PATCH, DELETE")
					w.Header().Set("Access-Control-Allow-Headers",
						"Accept, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, If-Match")
					if strings.HasPrefix(r.URL.Path, "/api/v1/") {
						w.Header().Set("Access-Control-Expose-Headers", "ETag")
					}
					log.Debug("CORS origin allowed", "origin", origin)
				}
			}
			if r.Method == "OPTIONS" {
				return
			}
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
	utils.ConfigureIdentityAuth(cfg.Auth.JWTSecret, storage.EnableWorkspaces(psqlInfo))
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
	default:
		log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	return log
}
