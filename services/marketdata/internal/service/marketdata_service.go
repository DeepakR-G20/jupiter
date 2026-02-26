package service

import (
	"context"
	"log"
	"sync"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/normalizer"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/publisher"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/repository"
)

const (
	// tickChanSize is the buffer size for the shared tick channel.
	tickChanSize = 8192
)

// MarketDataService orchestrates exchange adapters, normalization, caching, and publishing.
type MarketDataService struct {
	registry   *adapter.AdapterRegistry
	normalizer *normalizer.Normalizer
	cache      *repository.RedisCache
	publisher  *publisher.NATSPublisher

	tickCh   chan adapter.MarketTick
	cancelFn context.CancelFunc
	wg       sync.WaitGroup
}

// NewMarketDataService creates a new service that ties together all components.
func NewMarketDataService(
	registry *adapter.AdapterRegistry,
	norm *normalizer.Normalizer,
	cache *repository.RedisCache,
	pub *publisher.NATSPublisher,
) *MarketDataService {
	return &MarketDataService{
		registry:   registry,
		normalizer: norm,
		cache:      cache,
		publisher:  pub,
		tickCh:     make(chan adapter.MarketTick, tickChanSize),
	}
}

// Start connects every registered adapter, subscribes to the default
// instruments, and begins the tick processing pipeline.
func (s *MarketDataService) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	s.cancelFn = cancel

	// Start the tick processing goroutine.
	s.wg.Add(1)
	go s.processLoop(ctx)

	// Connect and subscribe each adapter.
	for _, a := range s.registry.All() {
		if err := a.Connect(ctx); err != nil {
			log.Printf("[service] failed to connect adapter %s: %v", a.Name(), err)
			continue
		}
		log.Printf("[service] adapter %s connected", a.Name())

		// Subscribe to default BTC & ETH instruments per adapter.
		symbols := defaultSymbols(a.Name())
		if len(symbols) > 0 {
			if err := a.SubscribeMarketData(ctx, symbols, s.tickCh); err != nil {
				log.Printf("[service] subscribe error for %s: %v", a.Name(), err)
			}
		}
	}

	return nil
}

// Stop gracefully shuts down all adapters and the processing pipeline.
func (s *MarketDataService) Stop(ctx context.Context) error {
	// Cancel the processing loop.
	if s.cancelFn != nil {
		s.cancelFn()
	}

	// Disconnect all adapters.
	for _, a := range s.registry.All() {
		if err := a.Disconnect(ctx); err != nil {
			log.Printf("[service] disconnect error for %s: %v", a.Name(), err)
		}
	}

	// Wait for the processing goroutine.
	s.wg.Wait()
	return nil
}

// GetSnapshot returns the latest cached tick for a single symbol.
func (s *MarketDataService) GetSnapshot(ctx context.Context, symbol string) (*adapter.MarketTick, error) {
	return s.cache.GetLatestTick(ctx, symbol)
}

// GetSnapshots returns the latest cached ticks for multiple symbols.
func (s *MarketDataService) GetSnapshots(ctx context.Context, symbols []string) ([]*adapter.MarketTick, error) {
	return s.cache.GetLatestTicks(ctx, symbols)
}

// processLoop reads ticks from the shared channel, normalizes them, and fans
// them out to the cache and the NATS publisher.
func (s *MarketDataService) processLoop(ctx context.Context) {
	defer s.wg.Done()

	for {
		select {
		case <-ctx.Done():
			log.Printf("[service] process loop stopping")
			return
		case tick, ok := <-s.tickCh:
			if !ok {
				return
			}
			normalized := s.normalizer.Normalize(&tick)

			// Update Redis cache.
			if err := s.cache.SetLatestTick(ctx, normalized.Symbol, normalized); err != nil {
				log.Printf("[service] cache set error: %v", err)
			}

			// Publish to NATS.
			if err := s.publisher.PublishTick(ctx, normalized); err != nil {
				log.Printf("[service] publish error: %v", err)
			}
		}
	}
}

// defaultSymbols returns the instruments to subscribe to for a given adapter.
func defaultSymbols(adapterName string) []string {
	switch adapterName {
	case "deribit":
		return []string{
			"BTC-PERPETUAL",
			"ETH-PERPETUAL",
		}
	case "binance":
		return []string{
			"btcusdt",
			"ethusdt",
		}
	default:
		return nil
	}
}
