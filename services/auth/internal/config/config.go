package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// Config holds all configuration for the auth service.
type Config struct {
	DatabaseURL      string
	JWTSecret        string
	JWTExpiry        time.Duration
	JWTRefreshExpiry time.Duration
	AuthServicePort  string

	// OIDC/SSO configuration.
	OIDCEnabled      bool
	OIDCIssuerURL    string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCRedirectURL  string
	OIDCScopes       []string
	OIDCRoleClaimKey string
	OIDCRoleMapping  map[string]string
}

// Load reads configuration from environment variables and returns a Config.
// It returns an error if required variables are missing.
func Load() (*Config, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL environment variable is required")
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		return nil, fmt.Errorf("JWT_SECRET environment variable is required")
	}

	jwtExpiryStr := os.Getenv("JWT_EXPIRY")
	if jwtExpiryStr == "" {
		jwtExpiryStr = "24h"
	}
	jwtExpiry, err := time.ParseDuration(jwtExpiryStr)
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_EXPIRY duration %q: %w", jwtExpiryStr, err)
	}

	jwtRefreshExpiryStr := os.Getenv("JWT_REFRESH_EXPIRY")
	if jwtRefreshExpiryStr == "" {
		jwtRefreshExpiryStr = "168h"
	}
	jwtRefreshExpiry, err := time.ParseDuration(jwtRefreshExpiryStr)
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_REFRESH_EXPIRY duration %q: %w", jwtRefreshExpiryStr, err)
	}

	port := os.Getenv("AUTH_SERVICE_PORT")
	if port == "" {
		port = "9002"
	}

	// OIDC/SSO configuration (optional).
	oidcEnabled := os.Getenv("OIDC_ENABLED") == "true" || os.Getenv("OIDC_ENABLED") == "1"

	var oidcIssuerURL, oidcClientID, oidcClientSecret, oidcRedirectURL, oidcRoleClaimKey string
	var oidcScopes []string
	var oidcRoleMapping map[string]string

	if oidcEnabled {
		oidcIssuerURL = os.Getenv("OIDC_ISSUER_URL")
		if oidcIssuerURL == "" {
			return nil, fmt.Errorf("OIDC_ISSUER_URL is required when OIDC is enabled")
		}

		oidcClientID = os.Getenv("OIDC_CLIENT_ID")
		if oidcClientID == "" {
			return nil, fmt.Errorf("OIDC_CLIENT_ID is required when OIDC is enabled")
		}

		oidcClientSecret = os.Getenv("OIDC_CLIENT_SECRET")

		oidcRedirectURL = os.Getenv("OIDC_REDIRECT_URL")
		if oidcRedirectURL == "" {
			return nil, fmt.Errorf("OIDC_REDIRECT_URL is required when OIDC is enabled")
		}

		scopesStr := os.Getenv("OIDC_SCOPES")
		if scopesStr == "" {
			oidcScopes = []string{"openid", "email", "profile"}
		} else {
			oidcScopes = strings.Split(scopesStr, ",")
			for i := range oidcScopes {
				oidcScopes[i] = strings.TrimSpace(oidcScopes[i])
			}
		}

		oidcRoleClaimKey = os.Getenv("OIDC_ROLE_CLAIM_KEY")
		if oidcRoleClaimKey == "" {
			oidcRoleClaimKey = "groups"
		}

		roleMappingStr := os.Getenv("OIDC_ROLE_MAPPING")
		if roleMappingStr != "" {
			oidcRoleMapping = make(map[string]string)
			if err := json.Unmarshal([]byte(roleMappingStr), &oidcRoleMapping); err != nil {
				return nil, fmt.Errorf("invalid OIDC_ROLE_MAPPING JSON: %w", err)
			}
		}
	}

	return &Config{
		DatabaseURL:      dbURL,
		JWTSecret:        jwtSecret,
		JWTExpiry:        jwtExpiry,
		JWTRefreshExpiry: jwtRefreshExpiry,
		AuthServicePort:  port,

		OIDCEnabled:      oidcEnabled,
		OIDCIssuerURL:    oidcIssuerURL,
		OIDCClientID:     oidcClientID,
		OIDCClientSecret: oidcClientSecret,
		OIDCRedirectURL:  oidcRedirectURL,
		OIDCScopes:       oidcScopes,
		OIDCRoleClaimKey: oidcRoleClaimKey,
		OIDCRoleMapping:  oidcRoleMapping,
	}, nil
}
