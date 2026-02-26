package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/recon/internal/config"
	"github.com/jupiter-trading/jupiter/services/recon/internal/handler"
	"github.com/jupiter-trading/jupiter/services/recon/internal/publisher"
	"github.com/jupiter-trading/jupiter/services/recon/internal/repository"
	"github.com/jupiter-trading/jupiter/services/recon/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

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
		"port", cfg.ReconPort,
		"schedule_interval_seconds", cfg.ScheduleInterval,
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
	nc, err := nats.Connect(cfg.NATSURL,
		nats.Name("jupiter-recon"),
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
	)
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
	reconRepo := repository.NewReconRepository(pool)

	// ── Create service ──────────────────────────────────────────────────
	reconSvc := service.NewReconService(reconRepo, pub, logger)

	// ── Create handler ──────────────────────────────────────────────────
	reconHandler := handler.NewReconHandler(reconSvc, logger)

	// ── Build chi router ────────────────────────────────────────────────
	r := chi.NewRouter()
	r.Get("/health", reconHandler.Health)
	r.Route("/recon", func(sub chi.Router) {
		sub.Mount("/", reconHandler.Routes())
	})

	// ── Start scheduled recon (optional background goroutine) ───────────
	if cfg.ScheduleInterval > 0 {
		go runScheduledRecon(ctx, reconSvc, logger, time.Duration(cfg.ScheduleInterval)*time.Second)
	}

	// ── Create and start HTTP server ────────────────────────────────────
	srv := &http.Server{
		Addr:         ":" + cfg.ReconPort,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second, // Recon can take time.
		IdleTimeout:  60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("recon service listening", "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()

	// ── Wait for shutdown signal ────────────────────────────────────────
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Info("received shutdown signal", "signal", sig.String())
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "error", err)
			cancel()
			return err
		}
	}

	// Graceful shutdown with a 10-second timeout.
	cancel() // stops the scheduled recon goroutine
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown error", "error", err)
		return err
	}

	logger.Info("recon service stopped")
	return nil
}

// runScheduledRecon periodically triggers reconciliation for all known exchanges.
// It runs until the context is cancelled.
func runScheduledRecon(ctx context.Context, svc *service.ReconService, logger *slog.Logger, interval time.Duration) {
	logger.Info("scheduled recon enabled", "interval", interval.String())
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Known exchanges to reconcile. In production this would be configurable
	// or derived from the instruments table.
	exchanges := []string{"deribit", "binance", "okx"}

	for {
		select {
		case <-ctx.Done():
			logger.Info("scheduled recon stopped")
			return
		case <-ticker.C:
			for _, exchange := range exchanges {
				logger.Info("scheduled recon triggered", "exchange", exchange)
				if _, err := svc.RunRecon(ctx, exchange); err != nil {
					if ctx.Err() != nil {
						return // context cancelled during recon
					}
					logger.Error("scheduled recon failed",
						"exchange", exchange,
						"error", err,
					)
				}
			}
		}
	}
}
