package config

import (
	"fmt"
	"os"
)

// Config holds all configuration for the position service.
type Config struct {
	DatabaseURL        string
	NATSURL            string
	PositionServicePort string
}

// Load reads configuration from environment variables.
// It returns an error if any required variable is missing.
func Load() (*Config, error) {
	cfg := &Config{
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		NATSURL:            os.Getenv("NATS_URL"),
		PositionServicePort: os.Getenv("POSITION_SERVICE_PORT"),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL environment variable is required")
	}

	if cfg.NATSURL == "" {
		cfg.NATSURL = "nats://localhost:4222"
	}

	if cfg.PositionServicePort == "" {
		cfg.PositionServicePort = "9004"
	}

	return cfg, nil
}
