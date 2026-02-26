package handler

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBInstrumentHandler reads instruments from PostgreSQL.
type DBInstrumentHandler struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewDBInstrumentHandler creates a new DBInstrumentHandler.
func NewDBInstrumentHandler(pool *pgxpool.Pool, logger *slog.Logger) *DBInstrumentHandler {
	return &DBInstrumentHandler{pool: pool, logger: logger}
}

type dbInstrumentDTO struct {
	InstrumentID   string   `json:"instrument_id"`
	Symbol         string   `json:"symbol"`
	Underlying     string   `json:"underlying"`
	AssetClass     string   `json:"asset_class"`
	InstrumentType string   `json:"instrument_type"`
	OptionType     *string  `json:"option_type,omitempty"`
	Strike         *float64 `json:"strike,omitempty"`
	Expiry         *string  `json:"expiry,omitempty"`
	Exchange       *string  `json:"exchange,omitempty"`
	SettlementCcy  string   `json:"settlement_ccy"`
	TickSize       *float64 `json:"tick_size,omitempty"`
	LotSize        *float64 `json:"lot_size,omitempty"`
	IsActive       bool     `json:"is_active"`
	CreatedAt      string   `json:"created_at"`
}

// ListInstruments handles GET /api/v1/instruments.
func (h *DBInstrumentHandler) ListInstruments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	assetClass := q.Get("asset_class")
	underlying := q.Get("underlying")
	instrType := q.Get("type")
	exchange := q.Get("exchange")
	search := q.Get("search")

	query := `SELECT instrument_id, symbol, underlying, asset_class, instrument_type,
		option_type, strike, expiry, exchange, settlement_ccy, tick_size, lot_size, is_active, created_at
		FROM instruments WHERE is_active = true`
	args := []any{}
	argN := 1

	if assetClass != "" {
		query += fmt.Sprintf(" AND asset_class = $%d", argN)
		args = append(args, assetClass)
		argN++
	}
	if underlying != "" {
		query += fmt.Sprintf(" AND underlying = $%d", argN)
		args = append(args, underlying)
		argN++
	}
	if instrType != "" {
		query += fmt.Sprintf(" AND instrument_type = $%d", argN)
		args = append(args, instrType)
		argN++
	}
	if exchange != "" {
		query += fmt.Sprintf(" AND exchange = $%d", argN)
		args = append(args, exchange)
		argN++
	}
	if search != "" {
		query += fmt.Sprintf(" AND (symbol ILIKE '%%' || $%d || '%%' OR underlying ILIKE '%%' || $%d || '%%')", argN, argN)
		args = append(args, search)
		argN++
	}

	query += " ORDER BY underlying, instrument_type, symbol LIMIT 1000"

	rows, err := h.pool.Query(r.Context(), query, args...)
	if err != nil {
		h.logger.Error("list instruments failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to query instruments")
		return
	}
	defer rows.Close()

	instruments := make([]dbInstrumentDTO, 0)
	for rows.Next() {
		var inst dbInstrumentDTO
		var expiry *time.Time
		var createdAt time.Time
		var tickSize, lotSize, strike *float64
		err := rows.Scan(
			&inst.InstrumentID, &inst.Symbol, &inst.Underlying, &inst.AssetClass, &inst.InstrumentType,
			&inst.OptionType, &strike, &expiry, &inst.Exchange,
			&inst.SettlementCcy, &tickSize, &lotSize, &inst.IsActive, &createdAt,
		)
		if err != nil {
			h.logger.Error("scan instrument row failed", slog.String("error", err.Error()))
			continue
		}
		inst.CreatedAt = createdAt.Format(time.RFC3339)
		if strike != nil {
			inst.Strike = strike
		}
		if expiry != nil {
			s := expiry.Format("2006-01-02T15:04:05Z")
			inst.Expiry = &s
		}
		if tickSize != nil {
			inst.TickSize = tickSize
		}
		if lotSize != nil {
			inst.LotSize = lotSize
		}
		instruments = append(instruments, inst)
	}

	writeJSON(w, http.StatusOK, map[string]any{"instruments": instruments})
}

// GetInstrument handles GET /api/v1/instruments/{id}.
func (h *DBInstrumentHandler) GetInstrument(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "instrument id is required")
		return
	}

	var inst dbInstrumentDTO
	var expiry *time.Time
	var createdAt time.Time
	var tickSize, lotSize, strike *float64
	err := h.pool.QueryRow(r.Context(),
		`SELECT instrument_id, symbol, underlying, asset_class, instrument_type,
		 option_type, strike, expiry, exchange, settlement_ccy, tick_size, lot_size, is_active, created_at
		 FROM instruments WHERE instrument_id = $1`, id,
	).Scan(
		&inst.InstrumentID, &inst.Symbol, &inst.Underlying, &inst.AssetClass, &inst.InstrumentType,
		&inst.OptionType, &strike, &expiry, &inst.Exchange,
		&inst.SettlementCcy, &tickSize, &lotSize, &inst.IsActive, &createdAt,
	)
	inst.CreatedAt = createdAt.Format(time.RFC3339)
	if err != nil {
		writeError(w, http.StatusNotFound, "instrument not found")
		return
	}
	if strike != nil {
		inst.Strike = strike
	}
	if expiry != nil {
		s := expiry.Format("2006-01-02T15:04:05Z")
		inst.Expiry = &s
	}
	if tickSize != nil {
		inst.TickSize = tickSize
	}
	if lotSize != nil {
		inst.LotSize = lotSize
	}

	writeJSON(w, http.StatusOK, inst)
}

// CreateInstrument handles POST /api/v1/instruments (admin only).
func (h *DBInstrumentHandler) CreateInstrument(w http.ResponseWriter, r *http.Request) {
	// For now, reuse the in-memory handler's request type — not needed for testing flow.
	writeError(w, http.StatusNotImplemented, "use seed script to create instruments")
}
