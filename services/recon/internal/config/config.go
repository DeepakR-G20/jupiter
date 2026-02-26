package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds all configuration for the reconciliation service.
type Config struct {
	ReconPort        string
	NATSURL          string
	DatabaseURL      string
	ScheduleInterval int // seconds between scheduled recon runs
}

// Load reads configuration from environment variables with the JUPITER_ prefix.
// It returns an error if any required variable is missing.
func Load() (*Config, error) {
	cfg := &Config{
		ReconPort:   os.Getenv("JUPITER_RECON_PORT"),
		NATSURL:     os.Getenv("JUPITER_NATS_URL"),
		DatabaseURL: os.Getenv("JUPITER_DATABASE_URL"),
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("JUPITER_DATABASE_URL environment variable is required")
	}

	if cfg.NATSURL == "" {
		cfg.NATSURL = "nats://localhost:4222"
	}

	if cfg.ReconPort == "" {
		cfg.ReconPort = "9007"
	}

	intervalStr := os.Getenv("JUPITER_RECON_SCHEDULE_INTERVAL")
	if intervalStr == "" {
		cfg.ScheduleInterval = 300
	} else {
		parsed, err := strconv.Atoi(intervalStr)
		if err != nil {
			return nil, fmt.Errorf("JUPITER_RECON_SCHEDULE_INTERVAL must be an integer: %w", err)
		}
		if parsed < 0 {
			return nil, fmt.Errorf("JUPITER_RECON_SCHEDULE_INTERVAL must be non-negative")
		}
		cfg.ScheduleInterval = parsed
	}

	return cfg, nil
}
