package grpc

import (
	"context"
	"fmt"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/service"
)

// Server wraps the gRPC server and the market data service.
type Server struct {
	grpcServer *grpc.Server
	health     *health.Server
	mdService  *service.MarketDataService
	port       string
}

// NewServer creates a new gRPC server configured with health checking and
// reflection. The actual proto-generated service handlers will be registered
// later when the proto stubs are available.
func NewServer(mdService *service.MarketDataService, port string) *Server {
	grpcServer := grpc.NewServer()

	// Register the standard gRPC health check service.
	healthServer := health.NewServer()
	healthpb.RegisterHealthServer(grpcServer, healthServer)

	// Enable server reflection for tools like grpcurl.
	reflection.Register(grpcServer)

	s := &Server{
		grpcServer: grpcServer,
		health:     healthServer,
		mdService:  mdService,
		port:       port,
	}

	// Mark the service as serving.
	healthServer.SetServingStatus("marketdata", healthpb.HealthCheckResponse_SERVING)

	return s
}

// Start begins listening on the configured port and serves gRPC requests.
// This is a blocking call.
func (s *Server) Start(_ context.Context) error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%s", s.port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	log.Printf("[grpc] serving on :%s", s.port)
	return s.grpcServer.Serve(lis)
}

// Stop gracefully shuts down the gRPC server.
func (s *Server) Stop() {
	s.health.SetServingStatus("marketdata", healthpb.HealthCheckResponse_NOT_SERVING)
	s.grpcServer.GracefulStop()
	log.Printf("[grpc] server stopped")
}
