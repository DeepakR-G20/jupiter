package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/nats-io/nats.go"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter/crypto"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/config"
	grpcserver "github.com/jupiter-trading/jupiter/services/marketdata/internal/grpc"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/normalizer"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/publisher"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/repository"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/service"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("starting market data service")

	// ------------------------------------------------------------------
	// Configuration
	// ------------------------------------------------------------------
	cfg := config.Load()

	// ------------------------------------------------------------------
	// Redis cache
	// ------------------------------------------------------------------
	cache, err := repository.NewRedisCache(cfg.RedisURL)
	if err != nil {
		log.Fatalf("redis init: %v", err)
	}
	defer cache.Close()
	log.Println("redis cache connected")

	// ------------------------------------------------------------------
	// NATS JetStream publisher
	// ------------------------------------------------------------------
	nc, err := nats.Connect(cfg.NATSURL)
	if err != nil {
		log.Fatalf("nats connect: %v", err)
	}
	defer nc.Close()

	js, err := nc.JetStream()
	if err != nil {
		log.Fatalf("jetstream init: %v", err)
	}

	pub, err := publisher.NewNATSPublisher(js)
	if err != nil {
		log.Fatalf("nats publisher: %v", err)
	}
	log.Println("nats publisher ready")

	// ------------------------------------------------------------------
	// Exchange adapters
	// ------------------------------------------------------------------
	registry := adapter.NewAdapterRegistry()

	deribitAdapter := crypto.NewDeribitAdapter(
		cfg.DeribitWSURL,
		cfg.DeribitAPIKey,
		cfg.DeribitAPISecret,
	)
	registry.Register(deribitAdapter)

	binanceAdapter := crypto.NewBinanceAdapter(cfg.BinanceWSURL)
	registry.Register(binanceAdapter)

	// ------------------------------------------------------------------
	// Normalizer
	// ------------------------------------------------------------------
	norm := normalizer.NewNormalizer()

	// ------------------------------------------------------------------
	// Market data service
	// ------------------------------------------------------------------
	mdService := service.NewMarketDataService(registry, norm, cache, pub)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := mdService.Start(ctx); err != nil {
		log.Fatalf("service start: %v", err)
	}
	log.Println("market data service started")

	// ------------------------------------------------------------------
	// gRPC server
	// ------------------------------------------------------------------
	srv := grpcserver.NewServer(mdService, cfg.MarketDataPort)

	go func() {
		if err := srv.Start(ctx); err != nil {
			log.Fatalf("grpc server: %v", err)
		}
	}()

	// ------------------------------------------------------------------
	// Graceful shutdown
	// ------------------------------------------------------------------
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("received signal %v, shutting down", sig)

	srv.Stop()
	if err := mdService.Stop(ctx); err != nil {
		log.Printf("service stop error: %v", err)
	}

	log.Println("market data service stopped")
}
