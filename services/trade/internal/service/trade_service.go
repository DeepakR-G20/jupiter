package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jupiter-trading/jupiter/services/trade/internal/domain"
	"github.com/jupiter-trading/jupiter/services/trade/internal/repository"
)

// EventPublisher is the interface that the service uses to publish trade events
// asynchronously after a transaction commits.
type EventPublisher interface {
	PublishTradeEvent(ctx context.Context, eventType string, data []byte) error
}

// TradeService implements the core trade lifecycle operations.
type TradeService struct {
	pool       *pgxpool.Pool
	tradeRepo  *repository.TradeRepository
	eventStore *repository.EventStore
	publisher  EventPublisher
	logger     *slog.Logger
}

// NewTradeService creates a new TradeService.
func NewTradeService(
	pool *pgxpool.Pool,
	tradeRepo *repository.TradeRepository,
	eventStore *repository.EventStore,
	publisher EventPublisher,
	logger *slog.Logger,
) *TradeService {
	return &TradeService{
		pool:       pool,
		tradeRepo:  tradeRepo,
		eventStore: eventStore,
		publisher:  publisher,
		logger:     logger,
	}
}

// CreateTrade creates a new trade, writes a creation event, and materialises
// the trade state -- all within a single database transaction.
func (s *TradeService) CreateTrade(ctx context.Context, req *domain.CreateTradeRequest) (*domain.Trade, error) {
	if err := ValidateCreateTrade(req); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	now := time.Now().UTC()
	tradeID := uuid.New()
	eventID := uuid.New()

	// Compute notional = quantity * price.
	notional := req.Quantity.Mul(req.Price)

	trade := &domain.Trade{
		TradeID:         tradeID,
		ExternalTradeID: req.ExternalTradeID,
		BookID:          req.BookID,
		InstrumentID:    req.InstrumentID,
		TradeStatus:     domain.TradeStatusLive,
		Direction:       req.Direction,
		Quantity:        req.Quantity,
		Price:           req.Price,
		Notional:        notional,
		TradeDate:       req.TradeDate,
		SettlementDate:  req.SettlementDate,
		Counterparty:    req.Counterparty,
		Venue:           req.Venue,
		Commission:      req.Commission,
		Fees:            req.Fees,
		TraderID:        req.TraderID,
		StrategyTag:     req.StrategyTag,
		Notes:           req.Notes,
		Version:         1,
		LatestEventID:   eventID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// Build the event payload (full trade snapshot).
	payload, err := json.Marshal(trade)
	if err != nil {
		return nil, fmt.Errorf("marshal trade payload: %w", err)
	}

	event := &domain.TradeEvent{
		EventID:      eventID,
		TradeID:      tradeID,
		EventType:    domain.EventTypeTradeCreated,
		EventVersion: 1,
		Payload:      payload,
		Diff:         nil, // no diff for creation
		ActorID:      req.ActorID,
		ActorIP:      req.ActorIP,
		Reason:       "trade created",
		CreatedAt:    now,
	}

	// Execute everything in a single transaction.
	err = repository.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.eventStore.AppendEvent(ctx, tx, event); err != nil {
			return fmt.Errorf("append creation event: %w", err)
		}
		if err := s.tradeRepo.UpsertTrade(ctx, tx, trade); err != nil {
			return fmt.Errorf("upsert trade: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("create trade transaction: %w", err)
	}

	// Publish event asynchronously -- failure here should not fail the trade.
	go func() {
		if pubErr := s.publisher.PublishTradeEvent(context.Background(), string(event.EventType), payload); pubErr != nil {
			s.logger.Error("failed to publish trade.created event",
				"trade_id", tradeID.String(),
				"error", pubErr,
			)
		}
	}()

	s.logger.Info("trade created",
		"trade_id", tradeID.String(),
		"event_id", eventID.String(),
	)

	return trade, nil
}

// GetTrade retrieves a single trade by its ID.
func (s *TradeService) GetTrade(ctx context.Context, id uuid.UUID) (*domain.Trade, error) {
	trade, err := s.tradeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get trade: %w", err)
	}
	return trade, nil
}

// ListTrades retrieves trades matching the given filters.
func (s *TradeService) ListTrades(ctx context.Context, filters domain.TradeFilter) ([]domain.Trade, int, error) {
	trades, total, err := s.tradeRepo.ListTrades(ctx, filters)
	if err != nil {
		return nil, 0, fmt.Errorf("list trades: %w", err)
	}
	return trades, total, nil
}

// AmendTrade applies an amendment to an existing trade. It loads the current state,
// computes a diff, writes an amendment event, and updates the materialised trade --
// all within a single transaction.
func (s *TradeService) AmendTrade(ctx context.Context, req *domain.AmendTradeRequest) (*domain.Trade, error) {
	if err := ValidateAmendTrade(req); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	// Load the existing trade.
	existing, err := s.tradeRepo.GetByID(ctx, req.TradeID)
	if err != nil {
		return nil, fmt.Errorf("load existing trade: %w", err)
	}

	// Only live or amended trades can be amended.
	if existing.TradeStatus != domain.TradeStatusLive && existing.TradeStatus != domain.TradeStatusAmended {
		return nil, fmt.Errorf("cannot amend trade with status %q", existing.TradeStatus)
	}

	// Compute diff and apply amendments.
	diff := make(map[string]interface{})
	now := time.Now().UTC()

	if req.Quantity != nil && !req.Quantity.Equal(existing.Quantity) {
		diff["quantity"] = map[string]string{"old": existing.Quantity.String(), "new": req.Quantity.String()}
		existing.Quantity = *req.Quantity
	}
	if req.Price != nil && !req.Price.Equal(existing.Price) {
		diff["price"] = map[string]string{"old": existing.Price.String(), "new": req.Price.String()}
		existing.Price = *req.Price
	}
	if req.SettlementDate != nil {
		diff["settlement_date"] = map[string]interface{}{"old": existing.SettlementDate, "new": req.SettlementDate}
		existing.SettlementDate = req.SettlementDate
	}
	if req.Counterparty != nil && *req.Counterparty != existing.Counterparty {
		diff["counterparty"] = map[string]string{"old": existing.Counterparty, "new": *req.Counterparty}
		existing.Counterparty = *req.Counterparty
	}
	if req.Venue != nil && *req.Venue != existing.Venue {
		diff["venue"] = map[string]string{"old": existing.Venue, "new": *req.Venue}
		existing.Venue = *req.Venue
	}
	if req.Commission != nil && !req.Commission.Equal(existing.Commission) {
		diff["commission"] = map[string]string{"old": existing.Commission.String(), "new": req.Commission.String()}
		existing.Commission = *req.Commission
	}
	if req.Fees != nil && !req.Fees.Equal(existing.Fees) {
		diff["fees"] = map[string]string{"old": existing.Fees.String(), "new": req.Fees.String()}
		existing.Fees = *req.Fees
	}
	if req.StrategyTag != nil && *req.StrategyTag != existing.StrategyTag {
		diff["strategy_tag"] = map[string]string{"old": existing.StrategyTag, "new": *req.StrategyTag}
		existing.StrategyTag = *req.StrategyTag
	}
	if req.Notes != nil && *req.Notes != existing.Notes {
		diff["notes"] = map[string]string{"old": existing.Notes, "new": *req.Notes}
		existing.Notes = *req.Notes
	}

	// Recalculate notional after potential quantity/price changes.
	existing.Notional = existing.Quantity.Mul(existing.Price)

	// Update metadata.
	existing.TradeStatus = domain.TradeStatusAmended
	existing.Version++
	existing.UpdatedAt = now

	eventID := uuid.New()
	existing.LatestEventID = eventID

	// Serialise payload and diff.
	payload, err := json.Marshal(existing)
	if err != nil {
		return nil, fmt.Errorf("marshal amended trade: %w", err)
	}

	diffJSON, err := json.Marshal(diff)
	if err != nil {
		return nil, fmt.Errorf("marshal diff: %w", err)
	}

	event := &domain.TradeEvent{
		EventID:      eventID,
		TradeID:      existing.TradeID,
		EventType:    domain.EventTypeTradeAmended,
		EventVersion: existing.Version,
		Payload:      payload,
		Diff:         diffJSON,
		ActorID:      req.ActorID,
		ActorIP:      req.ActorIP,
		Reason:       req.Reason,
		CreatedAt:    now,
	}

	// Execute in a single transaction.
	err = repository.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.eventStore.AppendEvent(ctx, tx, event); err != nil {
			return fmt.Errorf("append amendment event: %w", err)
		}
		if err := s.tradeRepo.UpsertTrade(ctx, tx, existing); err != nil {
			return fmt.Errorf("upsert amended trade: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("amend trade transaction: %w", err)
	}

	// Publish asynchronously.
	go func() {
		if pubErr := s.publisher.PublishTradeEvent(context.Background(), string(event.EventType), payload); pubErr != nil {
			s.logger.Error("failed to publish trade.amended event",
				"trade_id", existing.TradeID.String(),
				"error", pubErr,
			)
		}
	}()

	s.logger.Info("trade amended",
		"trade_id", existing.TradeID.String(),
		"event_id", eventID.String(),
		"version", existing.Version,
	)

	return existing, nil
}

// CancelTrade cancels an existing trade, writing a cancellation event and updating
// the materialised state within a single transaction.
func (s *TradeService) CancelTrade(ctx context.Context, tradeID uuid.UUID, reason string, actorID uuid.UUID, actorIP string) (*domain.Trade, error) {
	if tradeID == uuid.Nil {
		return nil, fmt.Errorf("trade_id is required")
	}
	if reason == "" {
		return nil, fmt.Errorf("reason is required for cancellation")
	}
	if actorID == uuid.Nil {
		return nil, fmt.Errorf("actor_id is required")
	}

	existing, err := s.tradeRepo.GetByID(ctx, tradeID)
	if err != nil {
		return nil, fmt.Errorf("load trade for cancellation: %w", err)
	}

	if existing.TradeStatus == domain.TradeStatusCancelled {
		return nil, fmt.Errorf("trade is already cancelled")
	}
	if existing.TradeStatus == domain.TradeStatusExpired || existing.TradeStatus == domain.TradeStatusMatured {
		return nil, fmt.Errorf("cannot cancel trade with status %q", existing.TradeStatus)
	}

	now := time.Now().UTC()
	eventID := uuid.New()

	existing.TradeStatus = domain.TradeStatusCancelled
	existing.Version++
	existing.LatestEventID = eventID
	existing.UpdatedAt = now

	payload, err := json.Marshal(existing)
	if err != nil {
		return nil, fmt.Errorf("marshal cancelled trade: %w", err)
	}

	diff, _ := json.Marshal(map[string]interface{}{
		"trade_status": map[string]string{"old": string(domain.TradeStatusLive), "new": string(domain.TradeStatusCancelled)},
	})

	event := &domain.TradeEvent{
		EventID:      eventID,
		TradeID:      tradeID,
		EventType:    domain.EventTypeTradeCancelled,
		EventVersion: existing.Version,
		Payload:      payload,
		Diff:         diff,
		ActorID:      actorID,
		ActorIP:      actorIP,
		Reason:       reason,
		CreatedAt:    now,
	}

	err = repository.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.eventStore.AppendEvent(ctx, tx, event); err != nil {
			return fmt.Errorf("append cancellation event: %w", err)
		}
		if err := s.tradeRepo.UpsertTrade(ctx, tx, existing); err != nil {
			return fmt.Errorf("upsert cancelled trade: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cancel trade transaction: %w", err)
	}

	// Publish asynchronously.
	go func() {
		if pubErr := s.publisher.PublishTradeEvent(context.Background(), string(event.EventType), payload); pubErr != nil {
			s.logger.Error("failed to publish trade.cancelled event",
				"trade_id", tradeID.String(),
				"error", pubErr,
			)
		}
	}()

	s.logger.Info("trade cancelled",
		"trade_id", tradeID.String(),
		"event_id", eventID.String(),
		"reason", reason,
	)

	return existing, nil
}

// GetTradeEvents retrieves the full event history for a trade.
func (s *TradeService) GetTradeEvents(ctx context.Context, tradeID uuid.UUID) ([]domain.TradeEvent, error) {
	events, err := s.eventStore.GetEventsForTrade(ctx, tradeID)
	if err != nil {
		return nil, fmt.Errorf("get trade events: %w", err)
	}
	return events, nil
}
