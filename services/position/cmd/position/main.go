package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/position/internal/config"
	"github.com/jupiter-trading/jupiter/services/position/internal/consumer"
	positionGRPC "github.com/jupiter-trading/jupiter/services/position/internal/grpc"
	"github.com/jupiter-trading/jupiter/services/position/internal/publisher"
	"github.com/jupiter-trading/jupiter/services/position/internal/repository"
	"github.com/jupiter-trading/jupiter/services/position/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	if err := run(logger); err != nil {
		logger.Error("fatal error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// ── Load configuration ──────────────────────────────────────────────
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger.Info("configuration loaded",
		"port", cfg.PositionServicePort,
	)

	// ── Connect to PostgreSQL ───────────────────────────────────────────
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		return err
	}
	logger.Info("connected to PostgreSQL")

	// ── Connect to NATS ─────────────────────────────────────────────────
	nc, err := nats.Connect(cfg.NATSURL)
	if err != nil {
		return err
	}
	defer nc.Close()

	js, err := nc.JetStream()
	if err != nil {
		return err
	}
	logger.Info("connected to NATS JetStream")

	// ── Create publisher ────────────────────────────────────────────────
	pub, err := publisher.NewNATSPublisher(js, logger)
	if err != nil {
		return err
	}

	// ── Create repository ───────────────────────────────────────────────
	positionRepo := repository.NewPositionRepository(pool)

	// ── Create service ──────────────────────────────────────────────────
	positionSvc := service.NewPositionService(positionRepo, pub, logger)

	// ── Create and start trade consumer (background goroutine) ──────────
	tradeConsumer := consumer.NewTradeConsumer(js, positionSvc, logger)
	consumerErrCh := make(chan error, 1)
	go func() {
		consumerErrCh <- tradeConsumer.Start(ctx)
	}()

	// ── Create and start gRPC server ────────────────────────────────────
	srv := positionGRPC.NewServer(positionSvc, cfg.PositionServicePort, logger)

	grpcErrCh := make(chan error, 1)
	go func() {
		grpcErrCh <- srv.Start()
	}()

	// ── Wait for shutdown signal ────────────────────────────────────────
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Info("received shutdown signal", "signal", sig.String())
		cancel() // stops the trade consumer
		srv.Stop(ctx)
		return nil
	case err := <-grpcErrCh:
		cancel()
		return err
	case err := <-consumerErrCh:
		// Consumer stopped unexpectedly.
		if err != nil {
			logger.Error("trade consumer stopped with error", "error", err)
		}
		cancel()
		srv.Stop(ctx)
		return err
	}
}
