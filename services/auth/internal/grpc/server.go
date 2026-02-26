package grpc

import (
	"context"
	"fmt"
	"log"
	"net"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"github.com/jupiter-trading/jupiter/services/auth/internal/domain"
	"github.com/jupiter-trading/jupiter/services/auth/internal/service"
)

// AuthServer implements the gRPC auth service.
// Once the proto is generated, this struct will embed the generated
// UnimplementedAuthServiceServer to satisfy the interface.
type AuthServer struct {
	authService *service.AuthService
}

// NewAuthServer creates a new AuthServer.
func NewAuthServer(authService *service.AuthService) *AuthServer {
	return &AuthServer{
		authService: authService,
	}
}

// Login authenticates a user and returns tokens.
func (s *AuthServer) Login(ctx context.Context, username, password string) (*service.LoginResult, error) {
	result, err := s.authService.Login(ctx, username, password)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return result, nil
}

// RefreshToken validates a refresh token and issues new tokens.
func (s *AuthServer) RefreshToken(ctx context.Context, refreshToken string) (*service.RefreshResult, error) {
	result, err := s.authService.RefreshToken(ctx, refreshToken)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return result, nil
}

// ValidateToken checks whether a token is valid.
func (s *AuthServer) ValidateToken(ctx context.Context, token string) (*service.ValidateResult, error) {
	result, err := s.authService.ValidateToken(ctx, token)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return result, nil
}

// CreateUser creates a new user.
func (s *AuthServer) CreateUser(ctx context.Context, req *domain.CreateUserRequest) (*domain.User, error) {
	user, err := s.authService.CreateUser(ctx, req)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return user, nil
}

// GetUser retrieves a user by ID.
func (s *AuthServer) GetUser(ctx context.Context, userID string) (*domain.User, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid user_id: %v", err)
	}

	user, err := s.authService.GetUser(ctx, id)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return user, nil
}

// ListUsers retrieves users matching the given filter.
func (s *AuthServer) ListUsers(ctx context.Context, filter domain.ListUsersFilter) ([]*domain.User, error) {
	users, err := s.authService.ListUsers(ctx, filter)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return users, nil
}

// UpdateUser applies partial updates to a user.
func (s *AuthServer) UpdateUser(ctx context.Context, req *domain.UpdateUserRequest) (*domain.User, error) {
	user, err := s.authService.UpdateUser(ctx, req)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return user, nil
}

// DeactivateUser deactivates a user by ID.
func (s *AuthServer) DeactivateUser(ctx context.Context, userID string) (*domain.User, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid user_id: %v", err)
	}

	user, err := s.authService.DeactivateUser(ctx, id)
	if err != nil {
		return nil, handleServiceError(err)
	}
	return user, nil
}

// handleServiceError maps service-level errors to gRPC status errors.
func handleServiceError(err error) error {
	switch {
	case err == service.ErrInvalidCredentials:
		return status.Errorf(codes.Unauthenticated, "%s", err.Error())
	case err == service.ErrInvalidToken:
		return status.Errorf(codes.Unauthenticated, "%s", err.Error())
	case err == service.ErrUserNotActive:
		return status.Errorf(codes.PermissionDenied, "%s", err.Error())
	case err == service.ErrUserNotFound:
		return status.Errorf(codes.NotFound, "%s", err.Error())
	default:
		return status.Errorf(codes.Internal, "internal error: %v", err)
	}
}

// Server wraps the gRPC server and the AuthServer for lifecycle management.
type Server struct {
	grpcServer *grpc.Server
	authServer *AuthServer
	port       string
}

// NewServer creates a new gRPC Server.
// Once proto generation is done, RegisterAuthServiceServer will be called here
// to register the AuthServer with the gRPC server.
func NewServer(authService *service.AuthService, port string) *Server {
	grpcServer := grpc.NewServer()

	authServer := NewAuthServer(authService)

	// TODO: Wire up generated proto registration once buf generate is run:
	//   authv1.RegisterAuthServiceServer(grpcServer, authServer)
	//
	// For now, we enable gRPC reflection so the server can be introspected.
	reflection.Register(grpcServer)

	return &Server{
		grpcServer: grpcServer,
		authServer: authServer,
		port:       port,
	}
}

// AuthHandler returns the underlying AuthServer for direct method invocation
// (useful for testing and for wiring up proto handlers later).
func (s *Server) AuthHandler() *AuthServer {
	return s.authServer
}

// GRPCServer returns the underlying grpc.Server for custom registration.
func (s *Server) GRPCServer() *grpc.Server {
	return s.grpcServer
}

// Start begins listening on the configured port and serves gRPC requests.
func (s *Server) Start() error {
	addr := fmt.Sprintf(":%s", s.port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}

	log.Printf("auth gRPC server listening on %s", addr)
	if err := s.grpcServer.Serve(lis); err != nil {
		return fmt.Errorf("gRPC server error: %w", err)
	}

	return nil
}

// Stop gracefully stops the gRPC server.
func (s *Server) Stop() {
	log.Println("stopping auth gRPC server...")
	s.grpcServer.GracefulStop()
}
