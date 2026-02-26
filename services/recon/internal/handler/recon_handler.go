package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/jupiter-trading/jupiter/services/recon/internal/domain"
	"github.com/jupiter-trading/jupiter/services/recon/internal/service"
)

// ReconHandler handles HTTP requests for the reconciliation service.
type ReconHandler struct {
	svc    *service.ReconService
	logger *slog.Logger
}

// NewReconHandler creates a new ReconHandler.
func NewReconHandler(svc *service.ReconService, logger *slog.Logger) *ReconHandler {
	return &ReconHandler{
		svc:    svc,
		logger: logger,
	}
}

// Routes returns a chi.Router with all reconciliation routes mounted.
func (h *ReconHandler) Routes() chi.Router {
	r := chi.NewRouter()

	r.Post("/run", h.RunRecon)
	r.Get("/breaks", h.GetBreaks)
	r.Get("/breaks/{breakId}", h.GetBreak)
	r.Post("/breaks/{breakId}/resolve", h.ResolveBreak)
	r.Get("/status", h.GetReconStatus)

	return r
}

// ---------------------------------------------------------------------------
// Request / Response DTOs
// ---------------------------------------------------------------------------

type runReconRequest struct {
	Exchange string `json:"exchange"`
}

type runReconResponse struct {
	RunID            string  `json:"run_id"`
	BreaksFound      int     `json:"breaks_found"`
	PositionsMatched int     `json:"positions_matched"`
	CompletedAt      *string `json:"completed_at,omitempty"`
}

type resolveBreakRequest struct {
	Resolution string `json:"resolution"`
	ResolvedBy string `json:"resolved_by"`
}

type breakDTO struct {
	BreakID          string  `json:"break_id"`
	RunID            string  `json:"run_id"`
	Exchange         string  `json:"exchange"`
	InstrumentSymbol string  `json:"instrument_symbol"`
	BreakType        string  `json:"break_type"`
	InternalQuantity float64 `json:"internal_quantity"`
	ExternalQuantity float64 `json:"external_quantity"`
	QuantityDiff     float64 `json:"quantity_diff"`
	InternalPrice    float64 `json:"internal_price"`
	ExternalPrice    float64 `json:"external_price"`
	Status           string  `json:"status"`
	Resolution       string  `json:"resolution"`
	ResolvedBy       string  `json:"resolved_by"`
	DetectedAt       string  `json:"detected_at"`
	ResolvedAt       *string `json:"resolved_at,omitempty"`
}

type exchangeStatusDTO struct {
	Exchange         string  `json:"exchange"`
	LastRecon        *string `json:"last_recon,omitempty"`
	PositionsMatched int     `json:"positions_matched"`
	OpenBreaks       int     `json:"open_breaks"`
	Status           string  `json:"status"`
}

type reconStatusResponse struct {
	LastRun       *string              `json:"last_run,omitempty"`
	OpenBreaks    int                  `json:"open_breaks"`
	ResolvedToday int                  `json:"resolved_today"`
	Exchanges     []exchangeStatusDTO  `json:"exchanges"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// RunRecon handles POST /recon/run.
func (h *ReconHandler) RunRecon(w http.ResponseWriter, r *http.Request) {
	var req runReconRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if req.Exchange == "" {
		writeError(w, http.StatusBadRequest, "exchange is required")
		return
	}

	run, err := h.svc.RunRecon(r.Context(), req.Exchange)
	if err != nil {
		h.logger.Error("run recon failed",
			slog.String("exchange", req.Exchange),
			slog.String("error", err.Error()),
		)
		writeError(w, http.StatusInternalServerError, "failed to run reconciliation")
		return
	}

	resp := runReconResponse{
		RunID:            run.RunID.String(),
		BreaksFound:      run.BreaksFound,
		PositionsMatched: run.PositionsMatched,
	}
	if run.CompletedAt != nil {
		ts := run.CompletedAt.Format(time.RFC3339)
		resp.CompletedAt = &ts
	}

	writeJSON(w, http.StatusOK, resp)
}

// GetBreaks handles GET /recon/breaks.
func (h *ReconHandler) GetBreaks(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	exchange := r.URL.Query().Get("exchange")

	breaks, err := h.svc.GetBreaks(r.Context(), status, exchange)
	if err != nil {
		h.logger.Error("get breaks failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to get breaks")
		return
	}

	dtos := make([]breakDTO, 0, len(breaks))
	for _, brk := range breaks {
		dtos = append(dtos, toBreakDTO(&brk))
	}

	writeJSON(w, http.StatusOK, map[string]any{"breaks": dtos})
}

// GetBreak handles GET /recon/breaks/{breakId}.
func (h *ReconHandler) GetBreak(w http.ResponseWriter, r *http.Request) {
	breakIDStr := chi.URLParam(r, "breakId")
	breakID, err := uuid.Parse(breakIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid break_id format")
		return
	}

	brk, err := h.svc.GetBreak(r.Context(), breakID)
	if err != nil {
		h.logger.Error("get break failed",
			slog.String("break_id", breakIDStr),
			slog.String("error", err.Error()),
		)
		writeError(w, http.StatusInternalServerError, "failed to get break")
		return
	}
	if brk == nil {
		writeError(w, http.StatusNotFound, "break not found")
		return
	}

	writeJSON(w, http.StatusOK, toBreakDTO(brk))
}

// ResolveBreak handles POST /recon/breaks/{breakId}/resolve.
func (h *ReconHandler) ResolveBreak(w http.ResponseWriter, r *http.Request) {
	breakIDStr := chi.URLParam(r, "breakId")
	breakID, err := uuid.Parse(breakIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid break_id format")
		return
	}

	var req resolveBreakRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if req.Resolution == "" {
		writeError(w, http.StatusBadRequest, "resolution is required")
		return
	}

	brk, err := h.svc.ResolveBreak(r.Context(), breakID, req.Resolution, req.ResolvedBy)
	if err != nil {
		h.logger.Error("resolve break failed",
			slog.String("break_id", breakIDStr),
			slog.String("error", err.Error()),
		)
		// Check if this is a not-found or already-resolved error.
		if brk == nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to resolve break")
		return
	}

	writeJSON(w, http.StatusOK, toBreakDTO(brk))
}

// GetReconStatus handles GET /recon/status.
func (h *ReconHandler) GetReconStatus(w http.ResponseWriter, r *http.Request) {
	lastRun, openBreaks, resolvedToday, exchangeStatuses, err := h.svc.GetReconStatus(r.Context())
	if err != nil {
		h.logger.Error("get recon status failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to get recon status")
		return
	}

	resp := reconStatusResponse{
		OpenBreaks:    openBreaks,
		ResolvedToday: resolvedToday,
		Exchanges:     make([]exchangeStatusDTO, 0, len(exchangeStatuses)),
	}

	if lastRun != nil {
		ts := lastRun.Format(time.RFC3339)
		resp.LastRun = &ts
	}

	for _, es := range exchangeStatuses {
		dto := exchangeStatusDTO{
			Exchange:         es.Exchange,
			PositionsMatched: es.PositionsMatched,
			OpenBreaks:       es.OpenBreaks,
			Status:           es.Status,
		}
		if es.LastRecon != nil {
			ts := es.LastRecon.Format(time.RFC3339)
			dto.LastRecon = &ts
		}
		resp.Exchanges = append(resp.Exchanges, dto)
	}

	writeJSON(w, http.StatusOK, resp)
}

// Health handles GET /health.
func (h *ReconHandler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ---------------------------------------------------------------------------
// JSON response helpers
// ---------------------------------------------------------------------------

// writeJSON writes a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, statusCode int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// writeError writes a JSON error response.
func writeError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, map[string]string{"error": message})
}

// ---------------------------------------------------------------------------
// DTO conversion
// ---------------------------------------------------------------------------

// toBreakDTO converts a domain Break to its JSON-friendly DTO representation.
func toBreakDTO(brk *domain.Break) breakDTO {
	dto := breakDTO{
		BreakID:          brk.BreakID.String(),
		RunID:            brk.RunID.String(),
		Exchange:         brk.Exchange,
		InstrumentSymbol: brk.InstrumentSymbol,
		BreakType:        brk.BreakType,
		InternalQuantity: decimalToFloat(brk.InternalQuantity),
		ExternalQuantity: decimalToFloat(brk.ExternalQuantity),
		QuantityDiff:     decimalToFloat(brk.QuantityDiff),
		InternalPrice:    decimalToFloat(brk.InternalPrice),
		ExternalPrice:    decimalToFloat(brk.ExternalPrice),
		Status:           brk.Status,
		Resolution:       brk.Resolution,
		ResolvedBy:       brk.ResolvedBy,
		DetectedAt:       brk.DetectedAt.Format(time.RFC3339),
	}
	if brk.ResolvedAt != nil {
		ts := brk.ResolvedAt.Format(time.RFC3339)
		dto.ResolvedAt = &ts
	}
	return dto
}

// decimalToFloat converts a shopspring decimal to float64 for JSON serialisation.
func decimalToFloat(d decimal.Decimal) float64 {
	f, _ := d.Float64()
	return f
}
