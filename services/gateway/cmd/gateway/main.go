package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/config"
	"github.com/jupiter-trading/jupiter/services/gateway/internal/handler"
	"github.com/jupiter-trading/jupiter/services/gateway/internal/router"
	"github.com/jupiter-trading/jupiter/services/gateway/internal/websocket"
)

func main() {
	// Set up structured logging.
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Load configuration from environment.
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("starting gateway",
		slog.String("port", cfg.Port),
		slog.String("nats_url", cfg.NATSURL),
		slog.String("risk_engine_url", cfg.RiskEngineURL),
		slog.String("chat_pricing_url", cfg.ChatPricingURL),
		slog.String("recon_service_url", cfg.ReconServiceURL),
	)

	// Connect to PostgreSQL (used by all direct handlers).
	dbPool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to connect to PostgreSQL", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer dbPool.Close()

	if err := dbPool.Ping(context.Background()); err != nil {
		logger.Error("failed to ping PostgreSQL", slog.String("error", err.Error()))
		os.Exit(1)
	}
	logger.Info("connected to PostgreSQL")

	// Create handlers — all use direct DB access (no gRPC needed).
	healthHandler := handler.NewHealthHandler()
	authHandler := handler.NewDirectAuthHandler(dbPool, cfg.JWTSecret, logger)
	tradeHandler := handler.NewDirectTradeHandler(dbPool, logger)
	instrumentHandler := handler.NewDBInstrumentHandler(dbPool, logger)
	bookHandler := handler.NewDBBookHandler(dbPool, logger)
	riskHandler := handler.NewRiskHandler(cfg.RiskEngineURL, logger)
	riskGreeksHandler := handler.NewRiskGreeksHandler(dbPool, cfg.RiskEngineURL, logger)
	chatHandler := handler.NewChatHandler(cfg.ChatPricingURL, logger)
	positionHandler := handler.NewPositionHandler(dbPool, logger)
	reconHandler := handler.NewReconHandler(cfg.ReconServiceURL, logger)

	// Try to connect to NATS (optional — continue without it for local dev).
	var wsHub *websocket.Hub
	var natsSub *websocket.NATSSubscriber
	var nc *nats.Conn

	nc, err = nats.Connect(cfg.NATSURL,
		nats.Name("jupiter-gateway"),
		nats.RetryOnFailedConnect(false),
		nats.MaxReconnects(3),
		nats.ReconnectWait(time.Second),
	)
	if err != nil {
		logger.Warn("NATS unavailable — WebSocket live updates disabled", slog.String("error", err.Error()))
	} else {
		defer nc.Close()
		logger.Info("connected to NATS")

		wsHub = websocket.NewHub(logger, cfg.JWTSecret)

		js, err := nc.JetStream()
		if err != nil {
			logger.Warn("JetStream unavailable", slog.String("error", err.Error()))
		} else {
			natsSub = websocket.NewNATSSubscriber(js, wsHub, logger)
			if err := natsSub.Start(context.Background()); err != nil {
				logger.Warn("failed to start NATS subscriber", slog.String("error", err.Error()))
				natsSub = nil
			}
		}
	}

	// Build the router.
	mux := router.New(router.Config{
		Logger:            logger,
		JWTSecret:         cfg.JWTSecret,
		CORSOrigins:       cfg.CORSOrigins,
		RateLimitPerSec:   cfg.RateLimitPerSec,
		HealthHandler:     healthHandler,
		AuthHandler:       authHandler,
		TradeHandler:      tradeHandler,
		InstrumentHandler: instrumentHandler,
		BookHandler:       bookHandler,
		RiskHandler:       riskHandler,
		RiskGreeksHandler: riskGreeksHandler,
		ChatHandler:       chatHandler,
		PositionHandler:   positionHandler,
		ReconHandler:      reconHandler,
		WSHub:             wsHub,
	})

	// Create the HTTP server.
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start the server in a goroutine.
	errCh := make(chan error, 1)
	go func() {
		logger.Info("gateway listening", slog.String("addr", srv.Addr))
		errCh <- srv.ListenAndServe()
	}()

	// Wait for interrupt signal or server error.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Info("received signal, shutting down", slog.String("signal", sig.String()))
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			logger.Error("server error", slog.String("error", err.Error()))
		}
	}

	// Stop the NATS subscriber if running.
	if natsSub != nil {
		natsSub.Stop()
	}

	// Graceful shutdown with a 10-second timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("shutdown error", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("gateway stopped")
}
