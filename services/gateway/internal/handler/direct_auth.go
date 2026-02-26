package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"
)

// DirectAuthHandler handles authentication by querying PostgreSQL directly.
// This bypasses the gRPC auth service for local/dev testing.
type DirectAuthHandler struct {
	pool      *pgxpool.Pool
	jwtSecret string
	logger    *slog.Logger
}

// NewDirectAuthHandler creates a new DirectAuthHandler.
func NewDirectAuthHandler(pool *pgxpool.Pool, jwtSecret string, logger *slog.Logger) *DirectAuthHandler {
	return &DirectAuthHandler{
		pool:      pool,
		jwtSecret: jwtSecret,
		logger:    logger,
	}
}

type dbUser struct {
	UserID       string
	Username     string
	Email        string
	PasswordHash string
	Role         string
	IsActive     bool
	CreatedAt    time.Time
}

// Login handles POST /api/v1/auth/login.
func (h *DirectAuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	user, err := h.getUserByUsername(r.Context(), req.Username)
	if err != nil {
		h.logger.Error("login: user lookup failed", slog.String("error", err.Error()))
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	if !user.IsActive {
		writeError(w, http.StatusForbidden, "user account is not active")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	accessToken, err := h.generateToken(user, "access", 24*time.Hour)
	if err != nil {
		h.logger.Error("login: token generation failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	refreshToken, err := h.generateToken(user, "refresh", 7*24*time.Hour)
	if err != nil {
		h.logger.Error("login: refresh token generation failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	h.logger.Info("user logged in", slog.String("username", user.Username), slog.String("user_id", user.UserID))

	writeJSON(w, http.StatusOK, loginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    86400,
		User: &userDTO{
			UserID:    user.UserID,
			Username:  user.Username,
			Email:     user.Email,
			Role:      user.Role,
			IsActive:  user.IsActive,
			CreatedAt: user.CreatedAt.Format("2006-01-02T15:04:05Z"),
		},
	})
}

// Refresh handles POST /api/v1/auth/refresh.
func (h *DirectAuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.RefreshToken == "" {
		writeError(w, http.StatusBadRequest, "refresh_token is required")
		return
	}

	token, err := jwt.Parse(req.RefreshToken, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(h.jwtSecret), nil
	})
	if err != nil || !token.Valid {
		writeError(w, http.StatusUnauthorized, "invalid or expired refresh token")
		return
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid token claims")
		return
	}

	userID, _ := claims["user_id"].(string)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "missing user_id in token")
		return
	}

	user, err := h.getUserByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "user not found")
		return
	}

	if !user.IsActive {
		writeError(w, http.StatusForbidden, "user account is not active")
		return
	}

	accessToken, err := h.generateToken(user, "access", 24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	newRefreshToken, err := h.generateToken(user, "refresh", 7*24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	writeJSON(w, http.StatusOK, refreshResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		ExpiresIn:    86400,
	})
}

// Me handles GET /api/v1/auth/me.
func (h *DirectAuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	user, err := h.getUserByID(r.Context(), userID)
	if err != nil {
		h.logger.Error("get user failed", slog.String("error", err.Error()), slog.String("user_id", userID))
		writeError(w, http.StatusNotFound, "user not found")
		return
	}

	writeJSON(w, http.StatusOK, &userDTO{
		UserID:    user.UserID,
		Username:  user.Username,
		Email:     user.Email,
		Role:      user.Role,
		IsActive:  user.IsActive,
		CreatedAt: user.CreatedAt.Format("2006-01-02T15:04:05Z"),
	})
}

func (h *DirectAuthHandler) getUserByUsername(ctx context.Context, username string) (*dbUser, error) {
	var u dbUser
	err := h.pool.QueryRow(ctx,
		`SELECT user_id, username, email, password_hash, role, is_active, created_at
		 FROM users WHERE username = $1`, username,
	).Scan(&u.UserID, &u.Username, &u.Email, &u.PasswordHash, &u.Role, &u.IsActive, &u.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("user not found")
		}
		return nil, err
	}
	return &u, nil
}

func (h *DirectAuthHandler) getUserByID(ctx context.Context, id string) (*dbUser, error) {
	var u dbUser
	err := h.pool.QueryRow(ctx,
		`SELECT user_id, username, email, password_hash, role, is_active, created_at
		 FROM users WHERE user_id = $1`, id,
	).Scan(&u.UserID, &u.Username, &u.Email, &u.PasswordHash, &u.Role, &u.IsActive, &u.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("user not found")
		}
		return nil, err
	}
	return &u, nil
}

func (h *DirectAuthHandler) generateToken(user *dbUser, tokenType string, expiry time.Duration) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"user_id":    user.UserID,
		"username":   user.Username,
		"role":       user.Role,
		"token_type": tokenType,
		"iat":        now.Unix(),
		"exp":        now.Add(expiry).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(h.jwtSecret))
}
