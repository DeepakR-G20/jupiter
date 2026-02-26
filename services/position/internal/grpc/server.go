package grpc

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"github.com/jupiter-trading/jupiter/services/position/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

// Server wraps a gRPC server and the PositionService it exposes.
type Server struct {
	grpcServer      *grpc.Server
	positionService *service.PositionService
	healthServer    *health.Server
	logger          *slog.Logger
	port            string
}

// NewServer creates a new gRPC Server that wraps the given PositionService.
func NewServer(positionService *service.PositionService, port string, logger *slog.Logger) *Server {
	grpcServer := grpc.NewServer()
	healthServer := health.NewServer()

	// Register the health service so load balancers and orchestrators can probe readiness.
	healthpb.RegisterHealthServer(grpcServer, healthServer)

	// Enable server reflection for development tooling (e.g. grpcurl, grpcui).
	reflection.Register(grpcServer)

	return &Server{
		grpcServer:      grpcServer,
		positionService: positionService,
		healthServer:    healthServer,
		logger:          logger,
		port:            port,
	}
}

// Start begins listening for gRPC connections on the configured port.
// It blocks until the server is stopped or an error occurs.
func (s *Server) Start() error {
	addr := fmt.Sprintf(":%s", s.port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	s.logger.Info("gRPC server starting", "address", addr)

	// Mark the service as serving.
	s.healthServer.SetServingStatus("position", healthpb.HealthCheckResponse_SERVING)

	if err := s.grpcServer.Serve(lis); err != nil {
		return fmt.Errorf("serve gRPC: %w", err)
	}

	return nil
}

// Stop gracefully shuts down the gRPC server.
func (s *Server) Stop(_ context.Context) {
	s.logger.Info("gRPC server shutting down")
	s.healthServer.SetServingStatus("position", healthpb.HealthCheckResponse_NOT_SERVING)
	s.grpcServer.GracefulStop()
}

// GRPCServer returns the underlying grpc.Server, which can be used
// to register additional services (e.g. proto-generated service servers).
func (s *Server) GRPCServer() *grpc.Server {
	return s.grpcServer
}

// PositionService returns the underlying PositionService for direct access
// when registering proto-generated service implementations.
func (s *Server) PositionService() *service.PositionService {
	return s.positionService
}
