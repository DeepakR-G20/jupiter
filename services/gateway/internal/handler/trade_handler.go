package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"

	commonv1 "github.com/jupiter-trading/jupiter/proto/gen/go/jupiter/common/v1"
	tradev1 "github.com/jupiter-trading/jupiter/proto/gen/go/jupiter/trade/v1"
)

// TradeHandler handles trade-related HTTP endpoints.
type TradeHandler struct {
	tradeClient tradev1.TradeServiceClient
	logger      *slog.Logger
}

// NewTradeHandler creates a new TradeHandler with the given gRPC trade client.
func NewTradeHandler(tradeClient tradev1.TradeServiceClient, logger *slog.Logger) *TradeHandler {
	return &TradeHandler{
		tradeClient: tradeClient,
		logger:      logger,
	}
}

// tradeDTO is the JSON representation of a trade.
type tradeDTO struct {
	TradeID         string  `json:"trade_id"`
	ExternalTradeID string  `json:"external_trade_id,omitempty"`
	BookID          string  `json:"book_id"`
	InstrumentID    string  `json:"instrument_id"`
	InstrumentSymbol string `json:"instrument_symbol,omitempty"`
	TradeStatus     string  `json:"trade_status"`
	Direction       string  `json:"direction"`
	Quantity        float64 `json:"quantity"`
	Price           float64 `json:"price"`
	Notional        float64 `json:"notional"`
	TradeDate       string  `json:"trade_date,omitempty"`
	SettlementDate  string  `json:"settlement_date,omitempty"`
	Counterparty    string  `json:"counterparty,omitempty"`
	Venue           string  `json:"venue,omitempty"`
	Commission      float64 `json:"commission"`
	Fees            float64 `json:"fees"`
	TraderID        string  `json:"trader_id"`
	StrategyTag     string  `json:"strategy_tag,omitempty"`
	Notes           string  `json:"notes,omitempty"`
	Version         int32   `json:"version"`
	CreatedAt       string  `json:"created_at,omitempty"`
	UpdatedAt       string  `json:"updated_at,omitempty"`
}

// createTradeRequest is the JSON body for POST /api/v1/trades.
type createTradeRequest struct {
	BookID          string  `json:"book_id"`
	InstrumentID    string  `json:"instrument_id"`
	Direction       string  `json:"direction"`
	Quantity        float64 `json:"quantity"`
	Price           float64 `json:"price"`
	Counterparty    string  `json:"counterparty"`
	Venue           string  `json:"venue"`
	StrategyTag     string  `json:"strategy_tag"`
	Notes           string  `json:"notes"`
	ExternalTradeID string  `json:"external_trade_id"`
	SettlementDate  string  `json:"settlement_date"`
}

// amendTradeRequest is the JSON body for PUT /api/v1/trades/:id.
type amendTradeRequest struct {
	Quantity    *float64 `json:"quantity,omitempty"`
	Price       *float64 `json:"price,omitempty"`
	StrategyTag *string  `json:"strategy_tag,omitempty"`
	Notes       *string  `json:"notes,omitempty"`
	Reason      string   `json:"reason"`
}

// cancelTradeRequest is the JSON body for DELETE /api/v1/trades/:id.
type cancelTradeRequest struct {
	Reason string `json:"reason"`
}

// tradeEventDTO is the JSON representation of a trade event.
type tradeEventDTO struct {
	EventID      string `json:"event_id"`
	TradeID      string `json:"trade_id"`
	EventType    string `json:"event_type"`
	EventVersion int32  `json:"event_version"`
	PayloadJSON  string `json:"payload_json,omitempty"`
	DiffJSON     string `json:"diff_json,omitempty"`
	ActorID      string `json:"actor_id"`
	Reason       string `json:"reason,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
}

// CreateTrade handles POST /api/v1/trades.
func (h *TradeHandler) CreateTrade(w http.ResponseWriter, r *http.Request) {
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

	direction := parseDirection(req.Direction)
	if direction == commonv1.Direction_DIRECTION_UNSPECIFIED {
		writeError(w, http.StatusBadRequest, "direction must be BUY or SELL")
		return
	}

	grpcReq := &tradev1.CreateTradeRequest{
		BookId:          req.BookID,
		InstrumentId:    req.InstrumentID,
		Direction:       direction,
		Quantity:        req.Quantity,
		Price:           req.Price,
		Counterparty:    req.Counterparty,
		Venue:           req.Venue,
		StrategyTag:     req.StrategyTag,
		Notes:           req.Notes,
		ExternalTradeId: req.ExternalTradeID,
	}

	if req.SettlementDate != "" {
		t, err := time.Parse("2006-01-02", req.SettlementDate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid settlement_date format, use YYYY-MM-DD")
			return
		}
		grpcReq.SettlementDate = timestamppb.New(t)
	}

	trade, err := h.tradeClient.CreateTrade(r.Context(), grpcReq)
	if err != nil {
		h.logger.Error("create trade failed",
			slog.String("error", err.Error()),
			slog.String("user_id", middleware.UserIDFromContext(r.Context())),
		)
		handleGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, protoTradeToDTO(trade))
}

// ListTrades handles GET /api/v1/trades.
func (h *TradeHandler) ListTrades(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	grpcReq := &tradev1.ListTradesRequest{
		BookId:       q.Get("book_id"),
		InstrumentId: q.Get("instrument_id"),
		TraderId:     q.Get("trader_id"),
	}

	// Parse status filter.
	if statusStr := q.Get("status"); statusStr != "" {
		grpcReq.StatusFilter = parseTradeStatus(statusStr)
	}

	// Parse date range.
	if fromStr := q.Get("from_date"); fromStr != "" {
		t, err := time.Parse("2006-01-02", fromStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid from_date format, use YYYY-MM-DD")
			return
		}
		grpcReq.FromDate = timestamppb.New(t)
	}

	if toStr := q.Get("to_date"); toStr != "" {
		t, err := time.Parse("2006-01-02", toStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid to_date format, use YYYY-MM-DD")
			return
		}
		grpcReq.ToDate = timestamppb.New(t)
	}

	// Parse pagination.
	pagination := &commonv1.PaginationRequest{}
	if ps := q.Get("page_size"); ps != "" {
		size, err := strconv.Atoi(ps)
		if err != nil || size <= 0 {
			writeError(w, http.StatusBadRequest, "page_size must be a positive integer")
			return
		}
		pagination.PageSize = int32(size)
	}
	if pt := q.Get("page_token"); pt != "" {
		pagination.PageToken = pt
	}
	grpcReq.Pagination = pagination

	resp, err := h.tradeClient.ListTrades(r.Context(), grpcReq)
	if err != nil {
		h.logger.Error("list trades failed", slog.String("error", err.Error()))
		handleGRPCError(w, err)
		return
	}

	trades := make([]*tradeDTO, 0, len(resp.GetTrades()))
	for _, t := range resp.GetTrades() {
		trades = append(trades, protoTradeToDTO(t))
	}

	result := map[string]any{
		"trades": trades,
	}
	if p := resp.GetPagination(); p != nil {
		result["next_page_token"] = p.GetNextPageToken()
		result["total_count"] = p.GetTotalCount()
	}

	writeJSON(w, http.StatusOK, result)
}

// GetTrade handles GET /api/v1/trades/:id.
func (h *TradeHandler) GetTrade(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	trade, err := h.tradeClient.GetTrade(r.Context(), &tradev1.GetTradeRequest{
		TradeId: tradeID,
	})
	if err != nil {
		h.logger.Error("get trade failed", slog.String("error", err.Error()), slog.String("trade_id", tradeID))
		handleGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, protoTradeToDTO(trade))
}

// AmendTrade handles PUT /api/v1/trades/:id.
func (h *TradeHandler) AmendTrade(w http.ResponseWriter, r *http.Request) {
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

	grpcReq := &tradev1.AmendTradeRequest{
		TradeId: tradeID,
		Reason:  req.Reason,
	}

	if req.Quantity != nil {
		grpcReq.Quantity = req.Quantity
	}
	if req.Price != nil {
		grpcReq.Price = req.Price
	}
	if req.StrategyTag != nil {
		grpcReq.StrategyTag = req.StrategyTag
	}
	if req.Notes != nil {
		grpcReq.Notes = req.Notes
	}

	trade, err := h.tradeClient.AmendTrade(r.Context(), grpcReq)
	if err != nil {
		h.logger.Error("amend trade failed", slog.String("error", err.Error()), slog.String("trade_id", tradeID))
		handleGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, protoTradeToDTO(trade))
}

// CancelTrade handles DELETE /api/v1/trades/:id.
func (h *TradeHandler) CancelTrade(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	var req cancelTradeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		// Allow empty body for simple cancellation.
		req.Reason = "cancelled via API"
	}

	if req.Reason == "" {
		req.Reason = "cancelled via API"
	}

	trade, err := h.tradeClient.CancelTrade(r.Context(), &tradev1.CancelTradeRequest{
		TradeId: tradeID,
		Reason:  req.Reason,
	})
	if err != nil {
		h.logger.Error("cancel trade failed", slog.String("error", err.Error()), slog.String("trade_id", tradeID))
		handleGRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, protoTradeToDTO(trade))
}

// GetTradeEvents handles GET /api/v1/trades/:id/events.
func (h *TradeHandler) GetTradeEvents(w http.ResponseWriter, r *http.Request) {
	tradeID := chi.URLParam(r, "id")
	if tradeID == "" {
		writeError(w, http.StatusBadRequest, "trade id is required")
		return
	}

	resp, err := h.tradeClient.GetTradeEvents(r.Context(), &tradev1.GetTradeEventsRequest{
		TradeId: tradeID,
	})
	if err != nil {
		h.logger.Error("get trade events failed", slog.String("error", err.Error()), slog.String("trade_id", tradeID))
		handleGRPCError(w, err)
		return
	}

	events := make([]*tradeEventDTO, 0, len(resp.GetEvents()))
	for _, e := range resp.GetEvents() {
		dto := &tradeEventDTO{
			EventID:      e.GetEventId(),
			TradeID:      e.GetTradeId(),
			EventType:    e.GetEventType(),
			EventVersion: e.GetEventVersion(),
			PayloadJSON:  e.GetPayloadJson(),
			DiffJSON:     e.GetDiffJson(),
			ActorID:      e.GetActorId(),
			Reason:       e.GetReason(),
		}
		if ts := e.GetCreatedAt(); ts != nil {
			dto.CreatedAt = ts.AsTime().Format("2006-01-02T15:04:05Z")
		}
		events = append(events, dto)
	}

	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// protoTradeToDTO converts a protobuf Trade to a JSON-friendly DTO.
func protoTradeToDTO(t *tradev1.Trade) *tradeDTO {
	dto := &tradeDTO{
		TradeID:          t.GetTradeId(),
		ExternalTradeID:  t.GetExternalTradeId(),
		BookID:           t.GetBookId(),
		InstrumentID:     t.GetInstrumentId(),
		InstrumentSymbol: t.GetInstrumentSymbol(),
		TradeStatus:      t.GetTradeStatus().String(),
		Direction:        t.GetDirection().String(),
		Quantity:         t.GetQuantity(),
		Price:            t.GetPrice(),
		Notional:         t.GetNotional(),
		Counterparty:     t.GetCounterparty(),
		Venue:            t.GetVenue(),
		Commission:       t.GetCommission(),
		Fees:             t.GetFees(),
		TraderID:         t.GetTraderId(),
		StrategyTag:      t.GetStrategyTag(),
		Notes:            t.GetNotes(),
		Version:          t.GetVersion(),
	}
	if ts := t.GetTradeDate(); ts != nil {
		dto.TradeDate = ts.AsTime().Format("2006-01-02T15:04:05Z")
	}
	if ts := t.GetSettlementDate(); ts != nil {
		dto.SettlementDate = ts.AsTime().Format("2006-01-02T15:04:05Z")
	}
	if ts := t.GetCreatedAt(); ts != nil {
		dto.CreatedAt = ts.AsTime().Format("2006-01-02T15:04:05Z")
	}
	if ts := t.GetUpdatedAt(); ts != nil {
		dto.UpdatedAt = ts.AsTime().Format("2006-01-02T15:04:05Z")
	}
	return dto
}

// parseDirection converts a string direction to the protobuf enum.
func parseDirection(s string) commonv1.Direction {
	switch s {
	case "BUY", "buy", "Buy":
		return commonv1.Direction_DIRECTION_BUY
	case "SELL", "sell", "Sell":
		return commonv1.Direction_DIRECTION_SELL
	default:
		return commonv1.Direction_DIRECTION_UNSPECIFIED
	}
}

// parseTradeStatus converts a string status to the protobuf enum.
func parseTradeStatus(s string) commonv1.TradeStatus {
	switch s {
	case "LIVE", "live":
		return commonv1.TradeStatus_TRADE_STATUS_LIVE
	case "AMENDED", "amended":
		return commonv1.TradeStatus_TRADE_STATUS_AMENDED
	case "CANCELLED", "cancelled":
		return commonv1.TradeStatus_TRADE_STATUS_CANCELLED
	case "EXPIRED", "expired":
		return commonv1.TradeStatus_TRADE_STATUS_EXPIRED
	case "MATURED", "matured":
		return commonv1.TradeStatus_TRADE_STATUS_MATURED
	default:
		return commonv1.TradeStatus_TRADE_STATUS_UNSPECIFIED
	}
}
