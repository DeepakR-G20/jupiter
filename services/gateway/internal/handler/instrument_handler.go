package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// InstrumentDTO is the JSON representation of a financial instrument.
type InstrumentDTO struct {
	InstrumentID   string  `json:"instrument_id"`
	Symbol         string  `json:"symbol"`
	Name           string  `json:"name"`
	AssetClass     string  `json:"asset_class"`
	InstrumentType string  `json:"instrument_type"`
	Underlying     string  `json:"underlying,omitempty"`
	Exchange       string  `json:"exchange,omitempty"`
	Currency       string  `json:"currency"`
	TickSize       float64 `json:"tick_size,omitempty"`
	LotSize        float64 `json:"lot_size,omitempty"`
	IsActive       bool    `json:"is_active"`
	CreatedAt      string  `json:"created_at,omitempty"`
}

// createInstrumentRequest is the JSON body for POST /api/v1/instruments.
type createInstrumentRequest struct {
	Symbol         string  `json:"symbol"`
	Name           string  `json:"name"`
	AssetClass     string  `json:"asset_class"`
	InstrumentType string  `json:"instrument_type"`
	Underlying     string  `json:"underlying"`
	Exchange       string  `json:"exchange"`
	Currency       string  `json:"currency"`
	TickSize       float64 `json:"tick_size"`
	LotSize        float64 `json:"lot_size"`
}

// InstrumentHandler handles instrument-related HTTP endpoints.
// Phase 1: Uses an in-memory store. Will be replaced with a gRPC service call
// once the instrument service is built.
type InstrumentHandler struct {
	mu          sync.RWMutex
	instruments map[string]*InstrumentDTO
	logger      *slog.Logger
}

// NewInstrumentHandler creates a new InstrumentHandler with an in-memory store.
func NewInstrumentHandler(logger *slog.Logger) *InstrumentHandler {
	return &InstrumentHandler{
		instruments: make(map[string]*InstrumentDTO),
		logger:      logger,
	}
}

// ListInstruments handles GET /api/v1/instruments.
// Supports filtering by asset_class, underlying, type, and exchange query params.
func (h *InstrumentHandler) ListInstruments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	assetClass := q.Get("asset_class")
	underlying := q.Get("underlying")
	instrType := q.Get("type")
	exchange := q.Get("exchange")

	h.mu.RLock()
	defer h.mu.RUnlock()

	result := make([]*InstrumentDTO, 0)
	for _, inst := range h.instruments {
		if assetClass != "" && inst.AssetClass != assetClass {
			continue
		}
		if underlying != "" && inst.Underlying != underlying {
			continue
		}
		if instrType != "" && inst.InstrumentType != instrType {
			continue
		}
		if exchange != "" && inst.Exchange != exchange {
			continue
		}
		result = append(result, inst)
	}

	writeJSON(w, http.StatusOK, map[string]any{"instruments": result})
}

// GetInstrument handles GET /api/v1/instruments/:id.
func (h *InstrumentHandler) GetInstrument(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "instrument id is required")
		return
	}

	h.mu.RLock()
	inst, ok := h.instruments[id]
	h.mu.RUnlock()

	if !ok {
		writeError(w, http.StatusNotFound, "instrument not found")
		return
	}

	writeJSON(w, http.StatusOK, inst)
}

// CreateInstrument handles POST /api/v1/instruments.
// This endpoint requires admin role.
func (h *InstrumentHandler) CreateInstrument(w http.ResponseWriter, r *http.Request) {
	var req createInstrumentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Symbol == "" {
		writeError(w, http.StatusBadRequest, "symbol is required")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.AssetClass == "" {
		writeError(w, http.StatusBadRequest, "asset_class is required")
		return
	}
	if req.InstrumentType == "" {
		writeError(w, http.StatusBadRequest, "instrument_type is required")
		return
	}
	if req.Currency == "" {
		writeError(w, http.StatusBadRequest, "currency is required")
		return
	}

	inst := &InstrumentDTO{
		InstrumentID:   uuid.New().String(),
		Symbol:         req.Symbol,
		Name:           req.Name,
		AssetClass:     req.AssetClass,
		InstrumentType: req.InstrumentType,
		Underlying:     req.Underlying,
		Exchange:       req.Exchange,
		Currency:       req.Currency,
		TickSize:       req.TickSize,
		LotSize:        req.LotSize,
		IsActive:       true,
		CreatedAt:      time.Now().UTC().Format("2006-01-02T15:04:05Z"),
	}

	h.mu.Lock()
	h.instruments[inst.InstrumentID] = inst
	h.mu.Unlock()

	h.logger.Info("instrument created",
		slog.String("instrument_id", inst.InstrumentID),
		slog.String("symbol", inst.Symbol),
	)

	writeJSON(w, http.StatusCreated, inst)
}
