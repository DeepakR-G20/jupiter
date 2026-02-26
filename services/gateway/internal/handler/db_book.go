package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"
)

// DBBookHandler reads and creates books from PostgreSQL.
type DBBookHandler struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewDBBookHandler creates a new DBBookHandler.
func NewDBBookHandler(pool *pgxpool.Pool, logger *slog.Logger) *DBBookHandler {
	return &DBBookHandler{pool: pool, logger: logger}
}

type dbBookDTO struct {
	BookID      string `json:"book_id"`
	BookName    string `json:"book_name"`
	Description string `json:"description"`
	BookType    string `json:"book_type"`
	OwnerID     string `json:"owner_id"`
	IsActive    bool   `json:"is_active"`
	CreatedAt   string `json:"created_at"`
}

// ListBooks handles GET /api/v1/books.
func (h *DBBookHandler) ListBooks(w http.ResponseWriter, r *http.Request) {
	rows, err := h.pool.Query(r.Context(),
		`SELECT book_id, book_name, book_type, owner_id, created_at FROM books ORDER BY book_name`)
	if err != nil {
		h.logger.Error("list books failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query books")
		return
	}
	defer rows.Close()

	books := make([]dbBookDTO, 0)
	for rows.Next() {
		var b dbBookDTO
		var createdAt time.Time
		err := rows.Scan(&b.BookID, &b.BookName, &b.BookType, &b.OwnerID, &createdAt)
		if err != nil {
			continue
		}
		b.IsActive = true
		b.CreatedAt = createdAt.Format("2006-01-02T15:04:05Z")
		books = append(books, b)
	}

	writeJSON(w, http.StatusOK, map[string]any{"books": books})
}

// GetBook handles GET /api/v1/books/{id}.
func (h *DBBookHandler) GetBook(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "book id is required")
		return
	}

	var b dbBookDTO
	var createdAt time.Time
	err := h.pool.QueryRow(r.Context(),
		`SELECT book_id, book_name, book_type, owner_id, created_at FROM books WHERE book_id = $1`, id,
	).Scan(&b.BookID, &b.BookName, &b.BookType, &b.OwnerID, &createdAt)
	if err != nil {
		writeError(w, http.StatusNotFound, "book not found")
		return
	}
	b.IsActive = true
	b.CreatedAt = createdAt.Format("2006-01-02T15:04:05Z")

	writeJSON(w, http.StatusOK, b)
}

// CreateBook handles POST /api/v1/books.
func (h *DBBookHandler) CreateBook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		BookType string `json:"book_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.BookType == "" {
		req.BookType = "trading"
	}

	ownerID := middleware.UserIDFromContext(r.Context())
	if ownerID == "" {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	bookID := uuid.New().String()
	now := time.Now().UTC()

	_, err := h.pool.Exec(r.Context(),
		`INSERT INTO books (book_id, book_name, book_type, owner_id, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $5)`,
		bookID, req.Name, req.BookType, ownerID, now,
	)
	if err != nil {
		h.logger.Error("create book failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to create book")
		return
	}

	writeJSON(w, http.StatusCreated, dbBookDTO{
		BookID:    bookID,
		BookName:  req.Name,
		BookType:  req.BookType,
		OwnerID:   ownerID,
		IsActive:  true,
		CreatedAt: now.Format("2006-01-02T15:04:05Z"),
	})
}
