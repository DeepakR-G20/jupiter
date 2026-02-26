package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"

	authv1 "github.com/jupiter-trading/jupiter/proto/gen/go/jupiter/auth/v1"
)

// AuthHandler handles authentication-related HTTP endpoints.
type AuthHandler struct {
	authClient authv1.AuthServiceClient
	logger     *slog.Logger
}

// NewAuthHandler creates a new AuthHandler with the given gRPC auth client.
func NewAuthHandler(authClient authv1.AuthServiceClient, logger *slog.Logger) *AuthHandler {
	return &AuthHandler{
		authClient: authClient,
		logger:     logger,
	}
}

// loginRequest is the JSON body for POST /api/v1/auth/login.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// loginResponse is the JSON response for a successful login.
type loginResponse struct {
	AccessToken  string   `json:"access_token"`
	RefreshToken string   `json:"refresh_token"`
	ExpiresIn    int64    `json:"expires_in"`
	User         *userDTO `json:"user"`
}

// userDTO is the JSON representation of a user.
type userDTO struct {
	UserID    string `json:"user_id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at,omitempty"`
}

// refreshRequest is the JSON body for POST /api/v1/auth/refresh.
type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// refreshResponse is the JSON response for a token refresh.
type refreshResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// Login handles POST /api/v1/auth/login.
// It forwards the login request to the auth gRPC service.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	resp, err := h.authClient.Login(r.Context(), &authv1.LoginRequest{
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		h.logger.Error("auth login failed", slog.String("error", err.Error()))
		handleGRPCError(w, err)
		return
	}

	out := loginResponse{
		AccessToken:  resp.GetAccessToken(),
		RefreshToken: resp.GetRefreshToken(),
		ExpiresIn:    resp.GetExpiresIn(),
	}

	if u := resp.GetUser(); u != nil {
		out.User = protoUserToDTO(u)
	}

	writeJSON(w, http.StatusOK, out)
}

// Refresh handles POST /api/v1/auth/refresh.
// It forwards the refresh token request to the auth gRPC service.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.RefreshToken == "" {
		writeError(w, http.StatusBadRequest, "refresh_token is required")
		return
	}

	resp, err := h.authClient.RefreshToken(r.Context(), &authv1.RefreshTokenRequest{
		RefreshToken: req.RefreshToken,
	})
	if err != nil {
		h.logger.Error("auth refresh failed", slog.String("error", err.Error()))
		handleGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, refreshResponse{
		AccessToken:  resp.GetAccessToken(),
		RefreshToken: resp.GetRefreshToken(),
		ExpiresIn:    resp.GetExpiresIn(),
	})
}

// Me handles GET /api/v1/auth/me.
// It returns the current user based on the JWT token in the request context.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	resp, err := h.authClient.GetUser(r.Context(), &authv1.GetUserRequest{
		UserId: userID,
	})
	if err != nil {
		h.logger.Error("get user failed", slog.String("error", err.Error()), slog.String("user_id", userID))
		handleGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, protoUserToDTO(resp))
}

// protoUserToDTO converts a protobuf User to a JSON-friendly DTO.
func protoUserToDTO(u *authv1.User) *userDTO {
	dto := &userDTO{
		UserID:   u.GetUserId(),
		Username: u.GetUsername(),
		Email:    u.GetEmail(),
		Role:     u.GetRole().String(),
		IsActive: u.GetIsActive(),
	}
	if ts := u.GetCreatedAt(); ts != nil {
		dto.CreatedAt = ts.AsTime().Format("2006-01-02T15:04:05Z")
	}
	return dto
}
