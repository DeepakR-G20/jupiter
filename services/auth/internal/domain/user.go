package domain

import (
	"fmt"
	"net/mail"
	"time"

	"github.com/google/uuid"
)

// User represents a user in the Jupiter trading platform.
type User struct {
	UserID       uuid.UUID `json:"user_id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	Role         Role      `json:"role"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CreateUserRequest represents the input for creating a new user.
type CreateUserRequest struct {
	Username string
	Email    string
	Password string
	Role     Role
}

// UpdateUserRequest represents the input for updating a user.
type UpdateUserRequest struct {
	UserID uuid.UUID
	Email  *string
	Role   *Role
}

// ListUsersFilter holds filtering parameters for listing users.
type ListUsersFilter struct {
	RoleFilter Role
	ActiveOnly bool
}

// Validate checks whether the CreateUserRequest fields are valid.
func (r *CreateUserRequest) Validate() error {
	if r.Username == "" {
		return fmt.Errorf("username is required")
	}
	if len(r.Username) < 3 {
		return fmt.Errorf("username must be at least 3 characters")
	}
	if len(r.Username) > 64 {
		return fmt.Errorf("username must be at most 64 characters")
	}
	if r.Email == "" {
		return fmt.Errorf("email is required")
	}
	if _, err := mail.ParseAddress(r.Email); err != nil {
		return fmt.Errorf("invalid email address: %w", err)
	}
	if r.Password == "" {
		return fmt.Errorf("password is required")
	}
	if len(r.Password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	if err := ValidateRole(r.Role); err != nil {
		return err
	}
	return nil
}

// Validate checks whether the UpdateUserRequest fields are valid.
func (r *UpdateUserRequest) Validate() error {
	if r.UserID == uuid.Nil {
		return fmt.Errorf("user_id is required")
	}
	if r.Email != nil {
		if *r.Email == "" {
			return fmt.Errorf("email cannot be empty")
		}
		if _, err := mail.ParseAddress(*r.Email); err != nil {
			return fmt.Errorf("invalid email address: %w", err)
		}
	}
	if r.Role != nil {
		if err := ValidateRole(*r.Role); err != nil {
			return err
		}
	}
	return nil
}

// NewUser creates a new User with a generated UUID and timestamps.
func NewUser(username, email, passwordHash string, role Role) *User {
	now := time.Now().UTC()
	return &User{
		UserID:       uuid.New(),
		Username:     username,
		Email:        email,
		PasswordHash: passwordHash,
		Role:         role,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}
