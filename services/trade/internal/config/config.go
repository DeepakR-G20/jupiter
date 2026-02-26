package config

import (
	"fmt"
	"os"
)

// Config holds all configuration for the trade service.
type Config struct {
	DatabaseURL      string
	NATSURL          string
	TradeServicePort string
}

// Load reads configuration from environment variables.
// It returns an error if any required variable is missing.
func Load() (*Config, error) {
	cfg := &Config{
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		NATSURL:          os.Getenv("NATS_URL"),
		TradeServicePort: os.Getenv("TRADE_SERVICE_PORT"),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL environment variable is required")
	}

	if cfg.NATSURL == "" {
		return nil, fmt.Errorf("NATS_URL environment variable is required")
	}

	if cfg.TradeServicePort == "" {
		cfg.TradeServicePort = "9001"
	}

	return cfg, nil
}
