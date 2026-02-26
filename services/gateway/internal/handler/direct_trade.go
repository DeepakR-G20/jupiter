package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"
)

// DirectTradeHandler handles trade CRUD by querying PostgreSQL directly.
type DirectTradeHandler struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewDirectTradeHandler creates a new DirectTradeHandler.
func NewDirectTradeHandler(pool *pgxpool.Pool, logger *slog.Logger) *DirectTradeHandler {
	return &DirectTradeHandler{
		pool:   pool,
		logger: logger,
	}
}

// CreateTrade handles POST /api/v1/trades.
func (h *DirectTradeHandler) CreateTrade(w http.ResponseWriter, r *http.Request) {
	var req createTradeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.BookID == "" {
		writeError(w, http.StatusBadRequest, "book_id is required")
		return
	}
	if req.InstrumentID == "" {
		writeError(w, http.StatusBadRequest, "instrument_id is required")
		return
	}
	if req.Quantity <= 0 {
		writeError(w, http.StatusBadRequest, "quantity must be positive")
		return
	}
	if req.Price <= 0 {
		writeError(w, http.StatusBadRequest, "price must be positive")
		return
	}

	dir := strings.ToLower(req.Direction)
	if dir != "buy" && dir != "sell" {
		writeError(w, http.StatusBadRequest, "direction must be buy or sell")
		return
	}

	traderID := middleware.UserIDFromContext(r.Context())
	if traderID == "" {
		traderID = "system"
	}

	tradeID := uuid.New().String()
	eventID := uuid.New().String()
	notional := req.Quantity * req.Price
	now := time.Now().UTC()

	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.logger.Error("create trade: begin tx failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback(r.Context())

	// Insert trade event (append-only).
	payload, _ := json.Marshal(map[string]any{
		"trade_id":      tradeID,
		"book_id":       req.BookID,
		"instrument_id": req.InstrumentID,
		"direction":     dir,
		"quantity":      req.Quantity,
		"price":         req.Price,
		"notional":      notional,
		"counterparty":  req.Counterparty,
		"venue":         req.Venue,
		"strategy_tag":  req.StrategyTag,
		"notes":         req.Notes,
		"trader_id":     traderID,
	})

	_, err = tx.Exec(r.Context(),
		`INSERT INTO trade_events (event_id, trade_id, event_type, event_version, payload, actor_id, reason)
		 VALUES ($1, $2, 'trade.created', 1, $3, $4, 'initial creation')`,
		eventID, tradeID, payload, traderID,
	)
	if err != nil {
		h.logger.Error("create trade: insert event failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to create trade event")
		return
	}

	// Insert trade (materialized state).
	_, err = tx.Exec(r.Context(),
		`INSERT INTO trades (trade_id, book_id, instrument_id, trade_status, direction, quantity, price, notional,
		 trade_date, counterparty, venue, strategy_tag, notes, trader_id, version, latest_event_id, created_at, updated_at)
		 VALUES ($1, $2, $3, 'live', $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 1, $14, $15, $15)`,
		tradeID, req.BookID, req.InstrumentID, dir, req.Quantity, req.Price, notional,
		now, req.Counterparty, req.Venue, req.StrategyTag, req.Notes, traderID, eventID, now,
	)
	if err != nil {
		h.logger.Error("create trade: insert trade failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to create trade")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		h.logger.Error("create trade: commit failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to commit trade")
		return
	}

	h.logger.Info("trade created",
		slog.String("trade_id", tradeID),
		slog.String("book_id", req.BookID),
		slog.String("instrument_id", req.InstrumentID),
	)

	writeJSON(w, http.StatusCreated, &tradeDTO{
		TradeID:      tradeID,
		BookID:       req.BookID,
		InstrumentID: req.InstrumentID,
		TradeStatus:  "live",
		Direction:    dir,
		Quantity:     req.Quantity,
		Price:        req.Price,
		Notional:     notional,
		TradeDate:    now.Format("2006-01-02T15:04:05Z"),
		Counterparty: req.Counterparty,
		Venue:        req.Venue,
		TraderID:     traderID,
		StrategyTag:  req.StrategyTag,
		Notes:        req.Notes,
		Version:      1,
		CreatedAt:    now.Format("2006-01-02T15:04:05Z"),
		UpdatedAt:    now.Format("2006-01-02T15:04:05Z"),
	})
}

// ListTrades handles GET /api/v1/trades.
func (h *DirectTradeHandler) ListTrades(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bookID := q.Get("book_id")
	instrumentID := q.Get("instrument_id")
	statusFilter := q.Get("status")

	query := `SELECT trade_id, book_id, instrument_id, trade_status, direction, quantity, price, notional,
		trade_date, COALESCE(counterparty, ''), COALESCE(venue, ''), COALESCE(strategy_tag, ''),
		COALESCE(notes, ''), trader_id, version, created_at, updated_at
		FROM trades WHERE 1=1`
	args := []any{}
	argN := 1

	if bookID != "" {
		query += fmt.Sprintf(" AND book_id = $%d", argN)
		args = append(args, bookID)
		argN++
	}
	if instrumentID != "" {
		query += fmt.Sprintf(" AND instrument_id = $%d", argN)
		args = append(args, instrumentID)
		argN++
	}
	if statusFilter != "" {
		query += fmt.Sprintf(" AND trade_status = $%d", argN)
		args = append(args, statusFilter)
		argN++
	}

	query += " ORDER BY created_at DESC LIMIT 500"

	rows, err := h.pool.Query(r.Context(), query, args...)
	if err != nil {
		h.logger.Error("list trades failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query trades")
		return
	}
	defer rows.Close()

	trades, err := h.scanTrades(rows)
	if err != nil {
		h.logger.Error("list trades scan failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to read trades")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"trades": trades})
}

// GetTrade handles GET /api/v1/trades/{id}.
func (h *DirectTradeHandler) GetTrade(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	trade, err := h.getTradeByID(r.Context(), tradeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "trade not found")
		return
	}

	writeJSON(w, http.StatusOK, trade)
}

// AmendTrade handles PUT /api/v1/trades/{id}.
func (h *DirectTradeHandler) AmendTrade(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	var req amendTradeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Reason == "" {
		writeError(w, http.StatusBadRequest, "reason is required for amendment")
		return
	}

	actorID := middleware.UserIDFromContext(r.Context())

	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback(r.Context())

	// Get current trade.
	var curQty, curPrice, curNotional float64
	var curVersion int32
	err = tx.QueryRow(r.Context(),
		`SELECT quantity, price, notional, version FROM trades WHERE trade_id = $1 AND trade_status = 'live'`,
		tradeID,
	).Scan(&curQty, &curPrice, &curNotional, &curVersion)
	if err != nil {
		writeError(w, http.StatusNotFound, "trade not found or not live")
		return
	}

	newQty := curQty
	newPrice := curPrice
	if req.Quantity != nil {
		newQty = *req.Quantity
	}
	if req.Price != nil {
		newPrice = *req.Price
	}
	newNotional := newQty * newPrice
	newVersion := curVersion + 1
	eventID := uuid.New().String()
	now := time.Now().UTC()

	diff, _ := json.Marshal(map[string]any{
		"quantity": map[string]any{"old": curQty, "new": newQty},
		"price":   map[string]any{"old": curPrice, "new": newPrice},
	})

	_, err = tx.Exec(r.Context(),
		`INSERT INTO trade_events (event_id, trade_id, event_type, event_version, diff, actor_id, reason)
		 VALUES ($1, $2, 'trade.amended', $3, $4, $5, $6)`,
		eventID, tradeID, newVersion, diff, actorID, req.Reason,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create amendment event")
		return
	}

	_, err = tx.Exec(r.Context(),
		`UPDATE trades SET quantity = $1, price = $2, notional = $3, trade_status = 'amended',
		 version = $4, latest_event_id = $5, updated_at = $6 WHERE trade_id = $7`,
		newQty, newPrice, newNotional, newVersion, eventID, now, tradeID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to amend trade")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit amendment")
		return
	}

	trade, _ := h.getTradeByID(r.Context(), tradeID)
	writeJSON(w, http.StatusOK, trade)
}

// CancelTrade handles DELETE /api/v1/trades/{id}.
func (h *DirectTradeHandler) CancelTrade(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	var req cancelTradeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.Reason = "cancelled via API"
	}
	if req.Reason == "" {
		req.Reason = "cancelled via API"
	}

	actorID := middleware.UserIDFromContext(r.Context())
	eventID := uuid.New().String()
	now := time.Now().UTC()

	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer tx.Rollback(r.Context())

	var curVersion int32
	err = tx.QueryRow(r.Context(),
		`SELECT version FROM trades WHERE trade_id = $1 AND trade_status IN ('live', 'amended')`,
		tradeID,
	).Scan(&curVersion)
	if err != nil {
		writeError(w, http.StatusNotFound, "trade not found or already cancelled")
		return
	}

	newVersion := curVersion + 1

	_, err = tx.Exec(r.Context(),
		`INSERT INTO trade_events (event_id, trade_id, event_type, event_version, actor_id, reason)
		 VALUES ($1, $2, 'trade.cancelled', $3, $4, $5)`,
		eventID, tradeID, newVersion, actorID, req.Reason,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create cancel event")
		return
	}

	_, err = tx.Exec(r.Context(),
		`UPDATE trades SET trade_status = 'cancelled', version = $1, latest_event_id = $2, updated_at = $3 WHERE trade_id = $4`,
		newVersion, eventID, now, tradeID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cancel trade")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit cancellation")
		return
	}

	trade, _ := h.getTradeByID(r.Context(), tradeID)
	writeJSON(w, http.StatusOK, trade)
}

// GetTradeEvents handles GET /api/v1/trades/{id}/events.
func (h *DirectTradeHandler) GetTradeEvents(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	rows, err := h.pool.Query(r.Context(),
		`SELECT event_id, trade_id, event_type, event_version, COALESCE(payload::text, ''), COALESCE(diff::text, ''), actor_id, COALESCE(reason, ''), created_at
		 FROM trade_events WHERE trade_id = $1 ORDER BY event_version ASC`, tradeID,
	)
	if err != nil {
		h.logger.Error("get trade events failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query events")
		return
	}
	defer rows.Close()

	events := make([]*tradeEventDTO, 0)
	for rows.Next() {
		var e tradeEventDTO
		var createdAt time.Time
		err := rows.Scan(&e.EventID, &e.TradeID, &e.EventType, &e.EventVersion,
			&e.PayloadJSON, &e.DiffJSON, &e.ActorID, &e.Reason, &createdAt)
		if err != nil {
			continue
		}
		e.CreatedAt = createdAt.Format("2006-01-02T15:04:05Z")
		events = append(events, &e)
	}

	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (h *DirectTradeHandler) getTradeByID(ctx context.Context, tradeID string) (*tradeDTO, error) {
	var t tradeDTO
	var tradeDate, createdAt, updatedAt time.Time
	err := h.pool.QueryRow(ctx,
		`SELECT trade_id, book_id, instrument_id, trade_status, direction, quantity, price, notional,
		 trade_date, COALESCE(counterparty, ''), COALESCE(venue, ''), COALESCE(strategy_tag, ''),
		 COALESCE(notes, ''), trader_id, version, created_at, updated_at
		 FROM trades WHERE trade_id = $1`, tradeID,
	).Scan(&t.TradeID, &t.BookID, &t.InstrumentID, &t.TradeStatus, &t.Direction,
		&t.Quantity, &t.Price, &t.Notional, &tradeDate,
		&t.Counterparty, &t.Venue, &t.StrategyTag, &t.Notes,
		&t.TraderID, &t.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	t.TradeDate = tradeDate.Format("2006-01-02T15:04:05Z")
	t.CreatedAt = createdAt.Format("2006-01-02T15:04:05Z")
	t.UpdatedAt = updatedAt.Format("2006-01-02T15:04:05Z")
	return &t, nil
}

func (h *DirectTradeHandler) scanTrades(rows pgx.Rows) ([]*tradeDTO, error) {
	trades := make([]*tradeDTO, 0)
	for rows.Next() {
		var t tradeDTO
		var tradeDate, createdAt, updatedAt time.Time
		err := rows.Scan(&t.TradeID, &t.BookID, &t.InstrumentID, &t.TradeStatus, &t.Direction,
			&t.Quantity, &t.Price, &t.Notional, &tradeDate,
			&t.Counterparty, &t.Venue, &t.StrategyTag, &t.Notes,
			&t.TraderID, &t.Version, &createdAt, &updatedAt)
		if err != nil {
			return nil, fmt.Errorf("scan trade row: %w", err)
		}
		t.TradeDate = tradeDate.Format("2006-01-02T15:04:05Z")
		t.CreatedAt = createdAt.Format("2006-01-02T15:04:05Z")
		t.UpdatedAt = updatedAt.Format("2006-01-02T15:04:05Z")
		trades = append(trades, &t)
	}
	return trades, rows.Err()
}
