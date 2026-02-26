package config

import (
	"os"
)

// Config holds all configuration for the market data service.
type Config struct {
	DatabaseURL        string
	RedisURL           string
	NATSURL            string
	MarketDataPort     string
	DeribitWSURL       string
	DeribitTestnet     bool
	DeribitAPIKey      string
	DeribitAPISecret   string
	BinanceWSURL       string
}

// Load reads configuration from environment variables, applying defaults where appropriate.
func Load() *Config {
	cfg := &Config{
		DatabaseURL:      getEnv("DATABASE_URL", ""),
		RedisURL:         getEnv("REDIS_URL", "redis://localhost:6379"),
		NATSURL:          getEnv("NATS_URL", "nats://localhost:4222"),
		MarketDataPort:   getEnv("MARKETDATA_SERVICE_PORT", "9003"),
		DeribitWSURL:     getEnv("DERIBIT_WS_URL", "wss://www.deribit.com/ws/api/v2"),
		DeribitTestnet:   getEnv("DERIBIT_TESTNET", "true") == "true",
		DeribitAPIKey:    getEnv("DERIBIT_API_KEY", ""),
		DeribitAPISecret: getEnv("DERIBIT_API_SECRET", ""),
		BinanceWSURL:     getEnv("BINANCE_WS_URL", "wss://stream.binance.com:9443/ws"),
	}

	// If testnet is enabled and no custom URL was set, switch to the testnet endpoint.
	if cfg.DeribitTestnet && os.Getenv("DERIBIT_WS_URL") == "" {
		cfg.DeribitWSURL = "wss://test.deribit.com/ws/api/v2"
	}

	return cfg
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok {
		return val
	}
	return fallback
}
