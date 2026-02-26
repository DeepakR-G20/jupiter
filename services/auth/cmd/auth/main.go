package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jupiter-trading/jupiter/services/auth/internal/config"
	authgrpc "github.com/jupiter-trading/jupiter/services/auth/internal/grpc"
	"github.com/jupiter-trading/jupiter/services/auth/internal/repository"
	"github.com/jupiter-trading/jupiter/services/auth/internal/service"
)

func main() {
	// Load configuration from environment.
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// Connect to PostgreSQL.
	ctx := context.Background()
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to parse database URL: %v", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	// Verify database connectivity.
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("failed to ping database: %v", err)
	}
	log.Println("connected to PostgreSQL")

	// Create repository.
	userRepo := repository.NewPostgresUserRepository(pool)

	// Create JWT service.
	jwtService := service.NewJWTService(cfg.JWTSecret, cfg.JWTExpiry, cfg.JWTRefreshExpiry)

	// Create auth service.
	authService := service.NewAuthService(userRepo, jwtService)

	// Create and start gRPC server.
	server := authgrpc.NewServer(authService, cfg.AuthServicePort)

	// Handle graceful shutdown.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigCh
		log.Printf("received signal %v, shutting down...", sig)
		server.Stop()
	}()

	log.Printf("starting auth service on port %s", cfg.AuthServicePort)
	if err := server.Start(); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
