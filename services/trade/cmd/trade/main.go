package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/trade/internal/config"
	tradeGRPC "github.com/jupiter-trading/jupiter/services/trade/internal/grpc"
	"github.com/jupiter-trading/jupiter/services/trade/internal/publisher"
	"github.com/jupiter-trading/jupiter/services/trade/internal/repository"
	"github.com/jupiter-trading/jupiter/services/trade/internal/service"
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
		"port", cfg.TradeServicePort,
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

	// ── Create repositories ─────────────────────────────────────────────
	tradeRepo := repository.NewTradeRepository(pool)
	eventStore := repository.NewEventStore(pool)

	// ── Create service ──────────────────────────────────────────────────
	tradeSvc := service.NewTradeService(pool, tradeRepo, eventStore, pub, logger)

	// ── Create and start gRPC server ────────────────────────────────────
	srv := tradeGRPC.NewServer(tradeSvc, cfg.TradeServicePort, logger)

	// Start the gRPC server in a goroutine.
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start()
	}()

	// ── Wait for shutdown signal ────────────────────────────────────────
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Info("received shutdown signal", "signal", sig.String())
		srv.Stop(ctx)
		return nil
	case err := <-errCh:
		return err
	}
}
