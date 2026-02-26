package oidc

import (
	"crypto"
	"crypto/rsa"
	_ "crypto/sha256" // Register SHA-256 hash.
	_ "crypto/sha512" // Register SHA-384 and SHA-512 hashes.
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// defaultJWKSCacheTTL is the default time-to-live for cached JWKS keys.
	defaultJWKSCacheTTL = 1 * time.Hour
)

// JWK represents a single JSON Web Key.
type JWK struct {
	Kty string `json:"kty"` // Key type (e.g., "RSA")
	Use string `json:"use"` // Key use (e.g., "sig")
	Kid string `json:"kid"` // Key ID
	Alg string `json:"alg"` // Algorithm (e.g., "RS256")
	N   string `json:"n"`   // RSA modulus (base64url)
	E   string `json:"e"`   // RSA exponent (base64url)
}

// JWKSet represents a JSON Web Key Set document.
type JWKSet struct {
	Keys []JWK `json:"keys"`
}

// cachedKey holds a parsed RSA public key along with its cache timestamp.
type cachedKey struct {
	key       *rsa.PublicKey
	fetchedAt time.Time
}

// JWKSClient fetches and caches JWKS keys from an OIDC provider.
type JWKSClient struct {
	jwksURL  string
	client   *http.Client
	cacheTTL time.Duration
	logger   *slog.Logger

	mu    sync.RWMutex
	cache map[string]*cachedKey
}

// NewJWKSClient creates a new JWKSClient that fetches keys from the given JWKS URL.
func NewJWKSClient(jwksURL string) *JWKSClient {
	return &JWKSClient{
		jwksURL:  jwksURL,
		client:   &http.Client{Timeout: 10 * time.Second},
		cacheTTL: defaultJWKSCacheTTL,
		logger:   slog.Default().With("component", "jwks"),
		cache:    make(map[string]*cachedKey),
	}
}

// GetKey retrieves an RSA public key by key ID (kid). It returns a cached key
// if available and not expired, otherwise it fetches fresh keys from the JWKS endpoint.
func (c *JWKSClient) GetKey(kid string) (*rsa.PublicKey, error) {
	// Check the cache first.
	c.mu.RLock()
	if cached, ok := c.cache[kid]; ok {
		if time.Since(cached.fetchedAt) < c.cacheTTL {
			c.mu.RUnlock()
			return cached.key, nil
		}
	}
	c.mu.RUnlock()

	// Cache miss or expired; fetch fresh keys.
	if err := c.refresh(); err != nil {
		return nil, fmt.Errorf("jwks: failed to refresh keys: %w", err)
	}

	// Look up the key again after refresh.
	c.mu.RLock()
	defer c.mu.RUnlock()

	cached, ok := c.cache[kid]
	if !ok {
		return nil, fmt.Errorf("jwks: key with kid %q not found", kid)
	}
	return cached.key, nil
}

// refresh fetches the JWKS document and updates the key cache.
func (c *JWKSClient) refresh() error {
	c.logger.Info("fetching JWKS", "url", c.jwksURL)

	resp, err := c.client.Get(c.jwksURL)
	if err != nil {
		return fmt.Errorf("failed to fetch JWKS: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("JWKS endpoint returned status %d: %s", resp.StatusCode, string(body))
	}

	var jwkSet JWKSet
	if err := json.NewDecoder(resp.Body).Decode(&jwkSet); err != nil {
		return fmt.Errorf("failed to decode JWKS: %w", err)
	}

	now := time.Now()
	newCache := make(map[string]*cachedKey)

	for _, jwk := range jwkSet.Keys {
		if jwk.Kty != "RSA" {
			c.logger.Debug("skipping non-RSA key", "kid", jwk.Kid, "kty", jwk.Kty)
			continue
		}

		pubKey, err := parseRSAPublicKey(jwk)
		if err != nil {
			c.logger.Warn("failed to parse RSA key", "kid", jwk.Kid, "error", err)
			continue
		}

		newCache[jwk.Kid] = &cachedKey{
			key:       pubKey,
			fetchedAt: now,
		}
	}

	c.mu.Lock()
	c.cache = newCache
	c.mu.Unlock()

	c.logger.Info("JWKS cache refreshed", "keys", len(newCache))
	return nil
}

// ValidateToken parses a JWT token string, validates its signature using the
// cached JWKS keys, and returns the parsed token with its claims.
func (c *JWKSClient) ValidateToken(tokenString string) (*Token, error) {
	// A JWT consists of three base64url-encoded parts separated by dots.
	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("jwks: invalid JWT format: expected 3 parts, got %d", len(parts))
	}

	// Decode the header to extract kid and alg.
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("jwks: failed to decode JWT header: %w", err)
	}

	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, fmt.Errorf("jwks: failed to parse JWT header: %w", err)
	}

	// Determine the hash function from the signing algorithm.
	hashFunc, err := hashForAlgorithm(header.Alg)
	if err != nil {
		return nil, fmt.Errorf("jwks: %w", err)
	}

	if header.Kid == "" {
		return nil, fmt.Errorf("jwks: JWT header missing kid")
	}

	// Get the RSA public key for this kid.
	pubKey, err := c.GetKey(header.Kid)
	if err != nil {
		return nil, fmt.Errorf("jwks: %w", err)
	}

	// Verify the RSA PKCS#1 v1.5 signature.
	signingInput := parts[0] + "." + parts[1]
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("jwks: failed to decode JWT signature: %w", err)
	}

	h := hashFunc.New()
	h.Write([]byte(signingInput))
	digest := h.Sum(nil)

	if err := rsa.VerifyPKCS1v15(pubKey, hashFunc, digest, signature); err != nil {
		return nil, fmt.Errorf("jwks: signature verification failed: %w", err)
	}

	// Decode the payload claims.
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("jwks: failed to decode JWT payload: %w", err)
	}

	var claims map[string]any
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, fmt.Errorf("jwks: failed to parse JWT payload: %w", err)
	}

	return &Token{
		Header: header,
		Claims: claims,
		Raw:    tokenString,
	}, nil
}

// Token represents a parsed and validated JWT token.
type Token struct {
	Header any            // Decoded JWT header.
	Claims any            // Decoded JWT payload as map[string]any.
	Raw    string         // The original raw JWT string.
}

// hashForAlgorithm returns the crypto.Hash for the given JWT algorithm.
func hashForAlgorithm(alg string) (crypto.Hash, error) {
	switch alg {
	case "RS256":
		return crypto.SHA256, nil
	case "RS384":
		return crypto.SHA384, nil
	case "RS512":
		return crypto.SHA512, nil
	default:
		return 0, fmt.Errorf("unsupported signing algorithm: %s", alg)
	}
}

// parseRSAPublicKey converts a JWK to an *rsa.PublicKey.
func parseRSAPublicKey(jwk JWK) (*rsa.PublicKey, error) {
	// Decode the modulus (n).
	nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil {
		return nil, fmt.Errorf("failed to decode modulus: %w", err)
	}
	n := new(big.Int).SetBytes(nBytes)

	// Decode the exponent (e).
	eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil {
		return nil, fmt.Errorf("failed to decode exponent: %w", err)
	}
	e := new(big.Int).SetBytes(eBytes)

	if !e.IsInt64() || e.Int64() > int64(1<<31-1) {
		return nil, fmt.Errorf("exponent is too large")
	}

	return &rsa.PublicKey{
		N: n,
		E: int(e.Int64()),
	}, nil
}
