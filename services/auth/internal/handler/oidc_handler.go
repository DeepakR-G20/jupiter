package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/jupiter-trading/jupiter/services/auth/internal/domain"
	"github.com/jupiter-trading/jupiter/services/auth/internal/oidc"
	"github.com/jupiter-trading/jupiter/services/auth/internal/repository"
	"github.com/jupiter-trading/jupiter/services/auth/internal/service"
)

const (
	// stateExpiry is how long an OIDC state/PKCE pair remains valid.
	stateExpiry = 10 * time.Minute

	// defaultSSORole is the default Jupiter role for auto-provisioned SSO users.
	defaultSSORole = domain.RoleTrader
)

// stateEntry holds the PKCE code verifier and creation time for an OIDC state parameter.
type stateEntry struct {
	codeVerifier string
	createdAt    time.Time
}

// StateStore is a thread-safe in-memory store for OIDC state parameters and PKCE verifiers.
type StateStore struct {
	mu      sync.Mutex
	entries map[string]*stateEntry
}

// NewStateStore creates a new StateStore.
func NewStateStore() *StateStore {
	return &StateStore{
		entries: make(map[string]*stateEntry),
	}
}

// Store saves a state/codeVerifier pair.
func (s *StateStore) Store(state, codeVerifier string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[state] = &stateEntry{
		codeVerifier: codeVerifier,
		createdAt:    time.Now(),
	}
}

// Consume retrieves and deletes a state entry, returning the code verifier.
// Returns an error if the state is not found or has expired.
func (s *StateStore) Consume(state string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.entries[state]
	if !ok {
		return "", fmt.Errorf("unknown or already consumed state parameter")
	}

	delete(s.entries, state)

	if time.Since(entry.createdAt) > stateExpiry {
		return "", fmt.Errorf("state parameter has expired")
	}

	return entry.codeVerifier, nil
}

// Cleanup removes expired state entries. Call periodically to prevent memory leaks.
func (s *StateStore) Cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for state, entry := range s.entries {
		if now.Sub(entry.createdAt) > stateExpiry {
			delete(s.entries, state)
		}
	}
}

// OIDCHandler handles HTTP requests for the OIDC authentication flow.
type OIDCHandler struct {
	provider    *oidc.OIDCProvider
	authService *service.AuthService
	jwtService  *service.JWTService
	userRepo    repository.UserRepository
	logger      *slog.Logger
	stateStore  *StateStore
}

// NewOIDCHandler creates a new OIDCHandler.
func NewOIDCHandler(
	provider *oidc.OIDCProvider,
	authService *service.AuthService,
	jwtService *service.JWTService,
	userRepo repository.UserRepository,
	logger *slog.Logger,
) *OIDCHandler {
	if logger == nil {
		logger = slog.Default()
	}

	h := &OIDCHandler{
		provider:    provider,
		authService: authService,
		jwtService:  jwtService,
		userRepo:    userRepo,
		logger:      logger.With("component", "oidc_handler"),
		stateStore:  NewStateStore(),
	}

	// Start a background goroutine to periodically clean up expired state entries.
	go h.cleanupLoop()

	return h
}

// cleanupLoop runs the state store cleanup every minute.
func (h *OIDCHandler) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		h.stateStore.Cleanup()
	}
}

// HandleLogin redirects the user to the OIDC provider's login page.
// GET /api/v1/auth/oidc/login
func (h *OIDCHandler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	authURL, state, codeVerifier, err := h.provider.AuthorizationURL()
	if err != nil {
		h.logger.Error("failed to generate authorization URL", "error", err)
		h.writeError(w, http.StatusInternalServerError, "failed to initiate SSO login")
		return
	}

	// Store the state and PKCE verifier for validation in the callback.
	h.stateStore.Store(state, codeVerifier)

	h.logger.Info("redirecting user to OIDC provider", "state", state)

	http.Redirect(w, r, authURL, http.StatusFound)
}

// HandleCallback processes the OIDC callback after successful authentication.
// GET /api/v1/auth/oidc/callback
func (h *OIDCHandler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	ctx := r.Context()

	// Check for error response from the provider.
	if errCode := r.URL.Query().Get("error"); errCode != "" {
		errDesc := r.URL.Query().Get("error_description")
		h.logger.Warn("OIDC provider returned error", "error", errCode, "description", errDesc)
		h.writeError(w, http.StatusBadRequest, fmt.Sprintf("SSO error: %s: %s", errCode, errDesc))
		return
	}

	// 1. Validate the state parameter.
	state := r.URL.Query().Get("state")
	if state == "" {
		h.writeError(w, http.StatusBadRequest, "missing state parameter")
		return
	}

	codeVerifier, err := h.stateStore.Consume(state)
	if err != nil {
		h.logger.Warn("invalid state parameter", "state", state, "error", err)
		h.writeError(w, http.StatusBadRequest, "invalid or expired state parameter")
		return
	}

	// 2. Exchange the authorization code for tokens.
	code := r.URL.Query().Get("code")
	if code == "" {
		h.writeError(w, http.StatusBadRequest, "missing authorization code")
		return
	}

	tokens, err := h.provider.ExchangeCode(ctx, code, codeVerifier)
	if err != nil {
		h.logger.Error("failed to exchange authorization code", "error", err)
		h.writeError(w, http.StatusBadGateway, "failed to exchange authorization code")
		return
	}

	// 3. Validate the ID token.
	claims, err := h.provider.ValidateIDToken(ctx, tokens.IDToken)
	if err != nil {
		h.logger.Error("failed to validate ID token", "error", err)
		h.writeError(w, http.StatusBadGateway, "failed to validate ID token")
		return
	}

	h.logger.Info("OIDC authentication successful",
		"sub", claims.Subject,
		"email", claims.Email,
		"name", claims.Name,
		"groups", claims.Groups,
	)

	// 4. Find or create the user in the Jupiter database.
	user, err := h.findOrCreateUser(ctx, claims)
	if err != nil {
		h.logger.Error("failed to find or create user", "error", err, "email", claims.Email)
		h.writeError(w, http.StatusInternalServerError, "failed to provision user account")
		return
	}

	// 5. Map OIDC roles to Jupiter roles and update the user if needed.
	if err := h.syncUserRoles(ctx, user, claims); err != nil {
		h.logger.Warn("failed to sync user roles", "error", err, "user_id", user.UserID)
		// Non-fatal: continue with the existing role.
	}

	// 6. Issue Jupiter JWT tokens.
	accessToken, err := h.jwtService.GenerateAccessToken(user.UserID, user.Role)
	if err != nil {
		h.logger.Error("failed to generate access token", "error", err)
		h.writeError(w, http.StatusInternalServerError, "failed to generate authentication token")
		return
	}

	refreshToken, err := h.jwtService.GenerateRefreshToken(user.UserID)
	if err != nil {
		h.logger.Error("failed to generate refresh token", "error", err)
		h.writeError(w, http.StatusInternalServerError, "failed to generate refresh token")
		return
	}

	h.logger.Info("issued Jupiter tokens for SSO user", "user_id", user.UserID, "email", user.Email)

	// 7. Return the tokens as JSON.
	h.writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  accessToken,
		"refresh_token": refreshToken,
		"expires_in":    h.jwtService.ExpirySeconds(),
		"token_type":    "Bearer",
		"user": map[string]any{
			"user_id":  user.UserID.String(),
			"username": user.Username,
			"email":    user.Email,
			"role":     user.Role.String(),
		},
	})
}

// findOrCreateUser looks up a user by email or creates a new one for first-time SSO login.
func (h *OIDCHandler) findOrCreateUser(ctx context.Context, claims *oidc.OIDCClaims) (*domain.User, error) {
	if claims.Email == "" {
		return nil, fmt.Errorf("OIDC claims missing email; cannot provision user")
	}

	// Try to find an existing user by email.
	user, err := h.userRepo.GetByEmail(ctx, claims.Email)
	if err == nil {
		// User exists. Check if active.
		if !user.IsActive {
			return nil, fmt.Errorf("user account %q is deactivated", claims.Email)
		}
		return user, nil
	}

	if !errors.Is(err, repository.ErrUserNotFound) {
		return nil, fmt.Errorf("failed to look up user by email: %w", err)
	}

	// User does not exist; auto-provision a new account.
	h.logger.Info("auto-provisioning new SSO user", "email", claims.Email, "name", claims.Name)

	// Generate a username from the email (the part before @).
	username := usernameFromEmail(claims.Email)

	// Generate a random placeholder password hash (SSO users don't use passwords).
	randomBytes := make([]byte, 32)
	if _, err := uuid.NewRandom(); err != nil {
		return nil, fmt.Errorf("failed to generate random data: %w", err)
	}
	placeholderHash, err := bcrypt.GenerateFromPassword(randomBytes, bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to generate placeholder password: %w", err)
	}

	now := time.Now().UTC()
	newUser := &domain.User{
		UserID:       uuid.New(),
		Username:     username,
		Email:        claims.Email,
		PasswordHash: string(placeholderHash),
		Role:         defaultSSORole,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	created, err := h.userRepo.CreateUser(ctx, newUser)
	if err != nil {
		// If username collision, try with a UUID suffix.
		if errors.Is(err, repository.ErrUsernameExists) {
			newUser.Username = username + "-" + uuid.New().String()[:8]
			created, err = h.userRepo.CreateUser(ctx, newUser)
			if err != nil {
				return nil, fmt.Errorf("failed to create SSO user (retry): %w", err)
			}
			return created, nil
		}
		if errors.Is(err, repository.ErrEmailExists) {
			// Race condition: another request created the user.
			// Try fetching again.
			return h.userRepo.GetByEmail(ctx, claims.Email)
		}
		return nil, fmt.Errorf("failed to create SSO user: %w", err)
	}

	return created, nil
}

// syncUserRoles updates the user's Jupiter role based on OIDC group mappings.
func (h *OIDCHandler) syncUserRoles(ctx context.Context, user *domain.User, claims *oidc.OIDCClaims) error {
	mappedRoles := h.provider.MapRoles(claims.Groups)
	if len(mappedRoles) == 0 {
		return nil
	}

	// Use the first valid mapped role (highest priority).
	for _, roleStr := range mappedRoles {
		role, err := domain.ParseRole(roleStr)
		if err != nil {
			h.logger.Debug("skipping invalid mapped role", "role", roleStr, "error", err)
			continue
		}

		if role != user.Role {
			h.logger.Info("updating user role from OIDC mapping",
				"user_id", user.UserID,
				"old_role", user.Role,
				"new_role", role,
			)
			user.Role = role
			if _, err := h.userRepo.UpdateUser(ctx, user); err != nil {
				return fmt.Errorf("failed to update user role: %w", err)
			}
		}
		break
	}

	return nil
}

// usernameFromEmail extracts a username from an email address.
func usernameFromEmail(email string) string {
	idx := 0
	for i, c := range email {
		if c == '@' {
			idx = i
			break
		}
	}
	if idx == 0 {
		return email
	}
	username := email[:idx]
	// Ensure minimum length.
	if len(username) < 3 {
		username = username + "-user"
	}
	return username
}

// writeJSON writes a JSON response with the given status code.
func (h *OIDCHandler) writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		h.logger.Error("failed to write JSON response", "error", err)
	}
}

// writeError writes a JSON error response.
func (h *OIDCHandler) writeError(w http.ResponseWriter, status int, message string) {
	h.writeJSON(w, status, map[string]string{
		"error": message,
	})
}
