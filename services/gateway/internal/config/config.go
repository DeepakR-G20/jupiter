package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds all configuration for the API gateway.
type Config struct {
	Port             string
	JWTSecret        string
	AuthServiceAddr  string
	TradeServiceAddr string
	NATSURL          string
	CORSOrigins      []string
	RateLimitPerSec  int
	RiskEngineURL    string
	ChatPricingURL   string
	ReconServiceURL  string
	DatabaseURL      string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (*Config, error) {
	cfg := &Config{
		Port:             envOrDefault("GATEWAY_PORT", "8080"),
		JWTSecret:        os.Getenv("JWT_SECRET"),
		AuthServiceAddr:  envOrDefault("AUTH_SERVICE_ADDR", "localhost:9002"),
		TradeServiceAddr: envOrDefault("TRADE_SERVICE_ADDR", "localhost:9001"),
		NATSURL:          envOrDefault("NATS_URL", "nats://localhost:4222"),
		RiskEngineURL:    envOrDefault("RISK_ENGINE_URL", "http://localhost:9005"),
		ChatPricingURL:   envOrDefault("CHAT_PRICING_URL", "http://localhost:9006"),
		ReconServiceURL:  envOrDefault("RECON_SERVICE_URL", "http://localhost:9007"),
		DatabaseURL:      envOrDefault("DATABASE_URL", "postgres://jupiter:jupiter@localhost:5432/jupiter?sslmode=disable"),
	}

	// CORS origins: comma-separated list or default to Vite dev server.
	origins := os.Getenv("CORS_ORIGINS")
	if origins != "" {
		cfg.CORSOrigins = splitAndTrim(origins)
	} else {
		cfg.CORSOrigins = []string{"http://localhost:5173"}
	}

	// Rate limit: requests per second per IP.
	rateStr := envOrDefault("RATE_LIMIT_PER_SEC", "100")
	rate, err := strconv.Atoi(rateStr)
	if err != nil {
		return nil, fmt.Errorf("invalid RATE_LIMIT_PER_SEC: %w", err)
	}
	cfg.RateLimitPerSec = rate

	if cfg.JWTSecret == "" {
		cfg.JWTSecret = "dev-jwt-secret-change-me"
	}

	return cfg, nil
}

func envOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

func splitAndTrim(s string) []string {
	var result []string
	for _, part := range splitString(s, ',') {
		trimmed := trimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func splitString(s string, sep byte) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == sep {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func trimSpace(s string) string {
	start := 0
	end := len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
