package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/jupiter-trading/jupiter/services/auth/internal/domain"
	"github.com/jupiter-trading/jupiter/services/auth/internal/repository"
)

// Common service-level errors.
var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrUserNotActive      = errors.New("user account is not active")
	ErrUserNotFound       = errors.New("user not found")
)

// LoginResult contains the result of a successful login.
type LoginResult struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int64
	User         *domain.User
}

// RefreshResult contains the result of a successful token refresh.
type RefreshResult struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int64
}

// ValidateResult contains the result of token validation.
type ValidateResult struct {
	Valid  bool
	UserID string
	Role   domain.Role
}

// AuthService contains the core authentication and user management business logic.
type AuthService struct {
	repo repository.UserRepository
	jwt  *JWTService
}

// NewAuthService creates a new AuthService.
func NewAuthService(repo repository.UserRepository, jwt *JWTService) *AuthService {
	return &AuthService{
		repo: repo,
		jwt:  jwt,
	}
}

// Login authenticates a user by username and password and returns tokens.
func (s *AuthService) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	if username == "" || password == "" {
		return nil, ErrInvalidCredentials
	}

	user, err := s.repo.GetByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("failed to look up user: %w", err)
	}

	if !user.IsActive {
		return nil, ErrUserNotActive
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	accessToken, err := s.jwt.GenerateAccessToken(user.UserID, user.Role)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := s.jwt.GenerateRefreshToken(user.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &LoginResult{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    s.jwt.ExpirySeconds(),
		User:         user,
	}, nil
}

// RefreshToken validates a refresh token and issues new access and refresh tokens.
func (s *AuthService) RefreshToken(ctx context.Context, refreshToken string) (*RefreshResult, error) {
	if refreshToken == "" {
		return nil, ErrInvalidToken
	}

	claims, err := s.jwt.ParseToken(refreshToken)
	if err != nil {
		return nil, ErrInvalidToken
	}

	if claims.TokenType != TokenTypeRefresh {
		return nil, ErrInvalidToken
	}

	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, ErrInvalidToken
	}

	// Verify the user still exists and is active.
	user, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return nil, ErrInvalidToken
		}
		return nil, fmt.Errorf("failed to look up user for refresh: %w", err)
	}

	if !user.IsActive {
		return nil, ErrUserNotActive
	}

	newAccessToken, err := s.jwt.GenerateAccessToken(user.UserID, user.Role)
	if err != nil {
		return nil, fmt.Errorf("failed to generate new access token: %w", err)
	}

	newRefreshToken, err := s.jwt.GenerateRefreshToken(user.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to generate new refresh token: %w", err)
	}

	return &RefreshResult{
		AccessToken:  newAccessToken,
		RefreshToken: newRefreshToken,
		ExpiresIn:    s.jwt.ExpirySeconds(),
	}, nil
}

// ValidateToken checks whether a token is valid and returns the user info from claims.
func (s *AuthService) ValidateToken(_ context.Context, token string) (*ValidateResult, error) {
	if token == "" {
		return &ValidateResult{Valid: false}, nil
	}

	claims, err := s.jwt.ParseToken(token)
	if err != nil {
		return &ValidateResult{Valid: false}, nil
	}

	if claims.TokenType != TokenTypeAccess {
		return &ValidateResult{Valid: false}, nil
	}

	return &ValidateResult{
		Valid:  true,
		UserID: claims.UserID,
		Role:   claims.Role,
	}, nil
}

// CreateUser creates a new user with a hashed password.
func (s *AuthService) CreateUser(ctx context.Context, req *domain.CreateUserRequest) (*domain.User, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	user := domain.NewUser(req.Username, req.Email, string(hashedPassword), req.Role)

	created, err := s.repo.CreateUser(ctx, user)
	if err != nil {
		if errors.Is(err, repository.ErrUsernameExists) {
			return nil, fmt.Errorf("username %q already exists", req.Username)
		}
		if errors.Is(err, repository.ErrEmailExists) {
			return nil, fmt.Errorf("email %q already exists", req.Email)
		}
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	return created, nil
}

// GetUser retrieves a user by their ID.
func (s *AuthService) GetUser(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if id == uuid.Nil {
		return nil, ErrUserNotFound
	}

	user, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	return user, nil
}

// ListUsers retrieves users matching the given filter.
func (s *AuthService) ListUsers(ctx context.Context, filter domain.ListUsersFilter) ([]*domain.User, error) {
	// Validate role filter if specified.
	if filter.RoleFilter != domain.RoleUnspecified {
		if err := domain.ValidateRole(filter.RoleFilter); err != nil {
			return nil, fmt.Errorf("invalid role filter: %w", err)
		}
	}

	users, err := s.repo.ListUsers(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to list users: %w", err)
	}

	return users, nil
}

// UpdateUser applies partial updates to a user.
func (s *AuthService) UpdateUser(ctx context.Context, req *domain.UpdateUserRequest) (*domain.User, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	// Fetch the existing user.
	user, err := s.repo.GetByID(ctx, req.UserID)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user for update: %w", err)
	}

	// Apply the updates.
	if req.Email != nil {
		user.Email = *req.Email
	}
	if req.Role != nil {
		user.Role = *req.Role
	}

	updated, err := s.repo.UpdateUser(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("failed to update user: %w", err)
	}

	return updated, nil
}

// DeactivateUser deactivates a user by their ID and returns the updated user.
func (s *AuthService) DeactivateUser(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if id == uuid.Nil {
		return nil, ErrUserNotFound
	}

	err := s.repo.DeactivateUser(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to deactivate user: %w", err)
	}

	// Return the updated user.
	user, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve deactivated user: %w", err)
	}

	return user, nil
}
