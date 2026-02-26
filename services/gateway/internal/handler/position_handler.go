package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PositionHandler handles position-related HTTP endpoints by querying
// PostgreSQL directly. This avoids the need for an HTTP or gRPC wrapper
// around the Position Service for simple read operations.
type PositionHandler struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewPositionHandler creates a new PositionHandler backed by a pgxpool connection.
func NewPositionHandler(pool *pgxpool.Pool, logger *slog.Logger) *PositionHandler {
	return &PositionHandler{
		pool:   pool,
		logger: logger,
	}
}

// positionDTO is the JSON representation returned to API clients.
type positionDTO struct {
	PositionID    string  `json:"position_id"`
	BookID        string  `json:"book_id"`
	InstrumentID  string  `json:"instrument_id"`
	NetQuantity   float64 `json:"net_quantity"`
	AvgEntryPrice float64 `json:"avg_entry_price"`
	RealizedPnl   float64 `json:"realized_pnl"`
	UpdatedAt     string  `json:"updated_at"`
}

// positionSummaryDTO is the aggregated summary returned for the summary endpoint.
type positionSummaryDTO struct {
	TotalPositions int     `json:"total_positions"`
	TotalRealizedPnl float64 `json:"total_realized_pnl"`
	BookCount      int     `json:"book_count"`
}

// positionColumns mirrors the position service's column order.
const gwPositionColumns = `position_id, book_id, instrument_id, net_quantity, avg_entry_price, realized_pnl, updated_at`

// ListPositions handles GET /api/v1/positions.
// Supports optional query parameters: book_id, underlying (instrument_id).
func (h *PositionHandler) ListPositions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bookID := q.Get("book_id")
	instrumentID := q.Get("instrument_id")

	var (
		query string
		args  []any
	)

	switch {
	case bookID != "" && instrumentID != "":
		query = fmt.Sprintf(`SELECT %s FROM positions WHERE book_id = $1 AND instrument_id = $2 ORDER BY updated_at DESC`, gwPositionColumns)
		args = []any{bookID, instrumentID}
	case bookID != "":
		query = fmt.Sprintf(`SELECT %s FROM positions WHERE book_id = $1 ORDER BY updated_at DESC`, gwPositionColumns)
		args = []any{bookID}
	case instrumentID != "":
		query = fmt.Sprintf(`SELECT %s FROM positions WHERE instrument_id = $1 ORDER BY updated_at DESC`, gwPositionColumns)
		args = []any{instrumentID}
	default:
		query = fmt.Sprintf(`SELECT %s FROM positions ORDER BY updated_at DESC`, gwPositionColumns)
	}

	positions, err := h.queryPositions(r.Context(), query, args...)
	if err != nil {
		h.logger.Error("list positions failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query positions")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"positions": positions})
}

// GetBookPositions handles GET /api/v1/positions/{bookId}.
// Returns all positions belonging to a specific trading book.
func (h *PositionHandler) GetBookPositions(w http.ResponseWriter, r *http.Request) {
	bookID := chi.URLParam(r, "bookId")
	if bookID == "" {
		writeError(w, http.StatusBadRequest, "book_id is required")
		return
	}

	query := fmt.Sprintf(`SELECT %s FROM positions WHERE book_id = $1 ORDER BY updated_at DESC`, gwPositionColumns)
	positions, err := h.queryPositions(r.Context(), query, bookID)
	if err != nil {
		h.logger.Error("get book positions failed",
			slog.String("error", err.Error()),
			slog.String("book_id", bookID),
		)
		writeError(w, http.StatusInternalServerError, "failed to query positions")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"positions": positions})
}

// GetSummary handles GET /api/v1/positions/summary.
// Returns an aggregated summary across all positions.
func (h *PositionHandler) GetSummary(w http.ResponseWriter, r *http.Request) {
	query := `SELECT
		COUNT(*) AS total_positions,
		COALESCE(SUM(realized_pnl::numeric), 0) AS total_realized_pnl,
		COUNT(DISTINCT book_id) AS book_count
	FROM positions`

	var summary positionSummaryDTO
	err := h.pool.QueryRow(r.Context(), query).Scan(
		&summary.TotalPositions,
		&summary.TotalRealizedPnl,
		&summary.BookCount,
	)
	if err != nil {
		h.logger.Error("get position summary failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query position summary")
		return
	}

	writeJSON(w, http.StatusOK, summary)
}

// queryPositions executes a query and returns a slice of positionDTOs.
func (h *PositionHandler) queryPositions(ctx context.Context, query string, args ...any) ([]positionDTO, error) {
	rows, err := h.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query positions: %w", err)
	}
	defer rows.Close()

	return scanPositionDTOs(rows)
}

// scanPositionDTOs scans pgx rows into positionDTO values.
func scanPositionDTOs(rows pgx.Rows) ([]positionDTO, error) {
	positions := make([]positionDTO, 0)
	for rows.Next() {
		var (
			p           positionDTO
			netQty      float64
			avgPrice    float64
			realizedPnl float64
			updatedAt   time.Time
		)
		err := rows.Scan(
			&p.PositionID,
			&p.BookID,
			&p.InstrumentID,
			&netQty,
			&avgPrice,
			&realizedPnl,
			&updatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan position row: %w", err)
		}
		p.NetQuantity = netQty
		p.AvgEntryPrice = avgPrice
		p.RealizedPnl = realizedPnl
		p.UpdatedAt = updatedAt.Format("2006-01-02T15:04:05Z")
		positions = append(positions, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate position rows: %w", err)
	}
	return positions, nil
}
