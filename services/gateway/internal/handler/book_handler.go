package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"
)

// BookDTO is the JSON representation of a trading book.
type BookDTO struct {
	BookID      string `json:"book_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	OwnerID     string `json:"owner_id"`
	IsActive    bool   `json:"is_active"`
	CreatedAt   string `json:"created_at,omitempty"`
}

// createBookRequest is the JSON body for POST /api/v1/books.
type createBookRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// BookHandler handles book-related HTTP endpoints.
// Phase 1: Uses an in-memory store. Will be replaced with a gRPC service call
// once the book service is built.
type BookHandler struct {
	mu     sync.RWMutex
	books  map[string]*BookDTO
	logger *slog.Logger
}

// NewBookHandler creates a new BookHandler with an in-memory store.
func NewBookHandler(logger *slog.Logger) *BookHandler {
	return &BookHandler{
		books:  make(map[string]*BookDTO),
		logger: logger,
	}
}

// ListBooks handles GET /api/v1/books.
func (h *BookHandler) ListBooks(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	result := make([]*BookDTO, 0, len(h.books))
	for _, book := range h.books {
		result = append(result, book)
	}

	writeJSON(w, http.StatusOK, map[string]any{"books": result})
}

// GetBook handles GET /api/v1/books/:id.
func (h *BookHandler) GetBook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "book id is required")
		return
	}

	h.mu.RLock()
	book, ok := h.books[id]
	h.mu.RUnlock()

	if !ok {
		writeError(w, http.StatusNotFound, "book not found")
		return
	}

	writeJSON(w, http.StatusOK, book)
}

// CreateBook handles POST /api/v1/books.
func (h *BookHandler) CreateBook(w http.ResponseWriter, r *http.Request) {
	var req createBookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	// Get the owner from the authenticated user context.
	ownerID := middleware.UserIDFromContext(r.Context())
	if ownerID == "" {
		ownerID = "system"
	}

	book := &BookDTO{
		BookID:      uuid.New().String(),
		Name:        req.Name,
		Description: req.Description,
		OwnerID:     ownerID,
		IsActive:    true,
		CreatedAt:   time.Now().UTC().Format("2006-01-02T15:04:05Z"),
	}

	h.mu.Lock()
	h.books[book.BookID] = book
	h.mu.Unlock()

	h.logger.Info("book created",
		slog.String("book_id", book.BookID),
		slog.String("name", book.Name),
		slog.String("owner_id", book.OwnerID),
	)

	writeJSON(w, http.StatusCreated, book)
}
