package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OIDCConfig holds the configuration for an OIDC provider.
type OIDCConfig struct {
	ProviderName string            // "google", "okta", "auth0", "azure", "keycloak", "generic"
	IssuerURL    string            // e.g., "https://accounts.google.com"
	ClientID     string            // OAuth2 client ID
	ClientSecret string            // OAuth2 client secret
	RedirectURL  string            // e.g., "http://localhost:8080/api/v1/auth/oidc/callback"
	Scopes       []string          // default: ["openid", "email", "profile"]
	RoleClaimKey string            // JWT claim key for roles (e.g., "groups", "roles", "realm_access.roles")
	RoleMapping  map[string]string // map OIDC group/role to Jupiter role
}

// OIDCTokens contains the tokens returned by the OIDC provider after code exchange.
type OIDCTokens struct {
	AccessToken  string
	IDToken      string
	RefreshToken string
	ExpiresIn    int64
}

// OIDCClaims contains the user claims extracted from an ID token.
type OIDCClaims struct {
	Subject string   // OIDC sub claim
	Email   string   // email claim
	Name    string   // name claim
	Groups  []string // roles/groups from the provider
}

// DiscoveryDocument represents the OIDC discovery endpoint response.
type DiscoveryDocument struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	UserinfoEndpoint      string   `json:"userinfo_endpoint"`
	JWKSUri               string   `json:"jwks_uri"`
	ScopesSupported       []string `json:"scopes_supported"`
}

// OIDCProvider handles OIDC authentication flows.
type OIDCProvider struct {
	config    OIDCConfig
	discovery *DiscoveryDocument
	jwks      *JWKSClient
	client    *http.Client
	logger    *slog.Logger
}

// NewOIDCProvider creates a provider and discovers the OIDC configuration
// by fetching the well-known OpenID configuration document.
func NewOIDCProvider(cfg OIDCConfig) (*OIDCProvider, error) {
	if cfg.IssuerURL == "" {
		return nil, fmt.Errorf("oidc: issuer URL is required")
	}
	if cfg.ClientID == "" {
		return nil, fmt.Errorf("oidc: client ID is required")
	}
	if cfg.RedirectURL == "" {
		return nil, fmt.Errorf("oidc: redirect URL is required")
	}

	// Default scopes if none provided.
	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{"openid", "email", "profile"}
	}

	// Default role claim key.
	if cfg.RoleClaimKey == "" {
		cfg.RoleClaimKey = "groups"
	}

	logger := slog.Default().With("component", "oidc", "provider", cfg.ProviderName)

	client := &http.Client{Timeout: 10 * time.Second}

	p := &OIDCProvider{
		config: cfg,
		client: client,
		logger: logger,
	}

	// Discover OIDC configuration.
	disc, err := p.discover()
	if err != nil {
		return nil, fmt.Errorf("oidc: discovery failed: %w", err)
	}
	p.discovery = disc

	// Validate that the discovered issuer matches the configured issuer URL.
	if p.discovery.Issuer != strings.TrimRight(cfg.IssuerURL, "/") {
		return nil, fmt.Errorf("oidc: issuer mismatch: configured %q, discovered %q", cfg.IssuerURL, p.discovery.Issuer)
	}

	// Initialize the JWKS client for token signature validation.
	if p.discovery.JWKSUri == "" {
		return nil, fmt.Errorf("oidc: discovery document does not contain jwks_uri")
	}
	p.jwks = NewJWKSClient(p.discovery.JWKSUri)

	logger.Info("oidc provider initialized",
		"issuer", p.discovery.Issuer,
		"authorization_endpoint", p.discovery.AuthorizationEndpoint,
		"token_endpoint", p.discovery.TokenEndpoint,
	)

	return p, nil
}

// discover fetches the OIDC discovery document from the well-known endpoint.
func (p *OIDCProvider) discover() (*DiscoveryDocument, error) {
	discoveryURL := strings.TrimRight(p.config.IssuerURL, "/") + "/.well-known/openid-configuration"

	p.logger.Info("fetching OIDC discovery document", "url", discoveryURL)

	resp, err := p.client.Get(discoveryURL)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch discovery document: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("discovery endpoint returned status %d: %s", resp.StatusCode, string(body))
	}

	var doc DiscoveryDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("failed to decode discovery document: %w", err)
	}

	if doc.AuthorizationEndpoint == "" {
		return nil, fmt.Errorf("discovery document missing authorization_endpoint")
	}
	if doc.TokenEndpoint == "" {
		return nil, fmt.Errorf("discovery document missing token_endpoint")
	}

	return &doc, nil
}

// AuthorizationURL generates the URL to redirect the user to for login.
// It returns the authorization URL, a random state parameter, and a PKCE code verifier.
func (p *OIDCProvider) AuthorizationURL() (string, string, string, error) {
	// Generate a random state parameter.
	state, err := generateRandomString(32)
	if err != nil {
		return "", "", "", fmt.Errorf("failed to generate state: %w", err)
	}

	// Generate PKCE code verifier and challenge.
	codeVerifier, err := generateRandomString(64)
	if err != nil {
		return "", "", "", fmt.Errorf("failed to generate code verifier: %w", err)
	}
	codeChallenge := generateCodeChallenge(codeVerifier)

	// Build the authorization URL.
	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {p.config.ClientID},
		"redirect_uri":          {p.config.RedirectURL},
		"scope":                 {strings.Join(p.config.Scopes, " ")},
		"state":                 {state},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}

	authURL := p.discovery.AuthorizationEndpoint + "?" + params.Encode()

	p.logger.Info("generated authorization URL", "state", state)

	return authURL, state, codeVerifier, nil
}

// ExchangeCode exchanges an authorization code for tokens using the token endpoint.
func (p *OIDCProvider) ExchangeCode(ctx context.Context, code, codeVerifier string) (*OIDCTokens, error) {
	if code == "" {
		return nil, fmt.Errorf("oidc: authorization code is required")
	}

	data := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {p.config.RedirectURL},
		"client_id":     {p.config.ClientID},
		"code_verifier": {codeVerifier},
	}

	// Include client_secret if provided (confidential clients).
	if p.config.ClientSecret != "" {
		data.Set("client_secret", p.config.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.discovery.TokenEndpoint, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("oidc: failed to create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc: token request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("oidc: failed to read token response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oidc: token endpoint returned status %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		IDToken      string `json:"id_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		TokenType    string `json:"token_type"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}

	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, fmt.Errorf("oidc: failed to decode token response: %w", err)
	}

	if tokenResp.Error != "" {
		return nil, fmt.Errorf("oidc: token error: %s: %s", tokenResp.Error, tokenResp.ErrorDesc)
	}

	if tokenResp.IDToken == "" {
		return nil, fmt.Errorf("oidc: token response did not contain an id_token")
	}

	p.logger.Info("successfully exchanged authorization code for tokens")

	return &OIDCTokens{
		AccessToken:  tokenResp.AccessToken,
		IDToken:      tokenResp.IDToken,
		RefreshToken: tokenResp.RefreshToken,
		ExpiresIn:    tokenResp.ExpiresIn,
	}, nil
}

// ValidateIDToken validates and parses an ID token, verifying its signature,
// issuer, audience, and expiry. It returns the extracted user claims.
func (p *OIDCProvider) ValidateIDToken(_ context.Context, rawIDToken string) (*OIDCClaims, error) {
	if rawIDToken == "" {
		return nil, fmt.Errorf("oidc: ID token is empty")
	}

	// Parse and validate the JWT using the JWKS client.
	token, err := p.jwks.ValidateToken(rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("oidc: ID token signature validation failed: %w", err)
	}

	// Extract and validate standard claims.
	claims, ok := token.Claims.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("oidc: failed to extract token claims")
	}

	// Validate issuer.
	iss, _ := claims["iss"].(string)
	expectedIssuer := strings.TrimRight(p.config.IssuerURL, "/")
	if iss != expectedIssuer {
		return nil, fmt.Errorf("oidc: issuer mismatch: expected %q, got %q", expectedIssuer, iss)
	}

	// Validate audience.
	if !p.validateAudience(claims) {
		return nil, fmt.Errorf("oidc: audience mismatch: token does not contain client_id %q", p.config.ClientID)
	}

	// Validate expiry.
	if err := p.validateExpiry(claims); err != nil {
		return nil, fmt.Errorf("oidc: %w", err)
	}

	// Extract user claims.
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, fmt.Errorf("oidc: ID token missing sub claim")
	}

	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)

	// Extract groups/roles using the configured claim key.
	groups := p.extractGroups(claims)

	return &OIDCClaims{
		Subject: sub,
		Email:   email,
		Name:    name,
		Groups:  groups,
	}, nil
}

// validateAudience checks that the token audience contains the configured client ID.
func (p *OIDCProvider) validateAudience(claims map[string]any) bool {
	aud := claims["aud"]
	switch v := aud.(type) {
	case string:
		return v == p.config.ClientID
	case []any:
		for _, a := range v {
			if s, ok := a.(string); ok && s == p.config.ClientID {
				return true
			}
		}
	}
	return false
}

// validateExpiry checks that the token has not expired.
func (p *OIDCProvider) validateExpiry(claims map[string]any) error {
	exp, ok := claims["exp"]
	if !ok {
		return fmt.Errorf("token missing exp claim")
	}

	var expTime float64
	switch v := exp.(type) {
	case float64:
		expTime = v
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return fmt.Errorf("invalid exp claim: %w", err)
		}
		expTime = f
	default:
		return fmt.Errorf("invalid exp claim type: %T", exp)
	}

	if time.Now().UTC().Unix() > int64(expTime) {
		return fmt.Errorf("token has expired")
	}

	return nil
}

// extractGroups extracts role/group claims from the token using the configured claim key.
// Supports dotted paths like "realm_access.roles" for Keycloak.
func (p *OIDCProvider) extractGroups(claims map[string]any) []string {
	keys := strings.Split(p.config.RoleClaimKey, ".")
	var current any = claims

	for _, key := range keys {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = m[key]
	}

	if current == nil {
		return nil
	}

	// Handle string arrays.
	switch v := current.(type) {
	case []any:
		groups := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				groups = append(groups, s)
			}
		}
		return groups
	case string:
		// Some providers return a single role as a string.
		return []string{v}
	}

	return nil
}

// MapRoles maps OIDC groups/roles to Jupiter roles using the configured role mapping.
// Returns the mapped Jupiter roles.
func (p *OIDCProvider) MapRoles(oidcGroups []string) []string {
	if len(p.config.RoleMapping) == 0 || len(oidcGroups) == 0 {
		return nil
	}

	var mapped []string
	for _, group := range oidcGroups {
		if jupiterRole, ok := p.config.RoleMapping[group]; ok {
			mapped = append(mapped, jupiterRole)
		}
	}
	return mapped
}

// Discovery returns the cached discovery document.
func (p *OIDCProvider) Discovery() *DiscoveryDocument {
	return p.discovery
}

// Config returns the provider's configuration.
func (p *OIDCProvider) Config() OIDCConfig {
	return p.config
}

// generateRandomString generates a cryptographically random URL-safe base64 string.
func generateRandomString(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// generateCodeChallenge generates a PKCE S256 code challenge from a code verifier.
func generateCodeChallenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}
