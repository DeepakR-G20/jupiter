package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/shopspring/decimal"

	"github.com/jupiter-trading/jupiter/services/position/internal/domain"
	"github.com/jupiter-trading/jupiter/services/position/internal/service"
)

// tradeEventPayload represents the JSON structure of a trade event published
// by the trade service. We only extract the fields needed for position updates.
type tradeEventPayload struct {
	TradeID      string `json:"TradeID"`
	BookID       string `json:"BookID"`
	InstrumentID string `json:"InstrumentID"`
	Direction    string `json:"Direction"`
	Quantity     string `json:"Quantity"`
	Price        string `json:"Price"`
	TradeStatus  string `json:"TradeStatus"`
}

// TradeConsumer consumes trade events from NATS JetStream and applies
// them to the position service.
type TradeConsumer struct {
	js      nats.JetStreamContext
	service *service.PositionService
	logger  *slog.Logger
	sub     *nats.Subscription
}

// NewTradeConsumer creates a new TradeConsumer.
func NewTradeConsumer(
	js nats.JetStreamContext,
	svc *service.PositionService,
	logger *slog.Logger,
) *TradeConsumer {
	return &TradeConsumer{
		js:      js,
		service: svc,
		logger:  logger,
	}
}

// Start begins consuming trade events from NATS JetStream.
// It subscribes to the "trade.>" subject with a durable consumer named "position-service".
// This method blocks until the context is cancelled.
func (c *TradeConsumer) Start(ctx context.Context) error {
	sub, err := c.js.Subscribe(
		"trade.>",
		c.handleMessage,
		nats.Durable("position-service"),
		nats.ManualAck(),
		nats.AckWait(nats.DefaultTimeout),
		nats.DeliverAll(),
	)
	if err != nil {
		return fmt.Errorf("subscribe to trade.>: %w", err)
	}
	c.sub = sub

	c.logger.Info("trade consumer started",
		"subject", "trade.>",
		"durable", "position-service",
	)

	// Block until the context is cancelled.
	<-ctx.Done()
	return c.Stop()
}

// Stop gracefully stops the consumer by unsubscribing and draining.
func (c *TradeConsumer) Stop() error {
	if c.sub == nil {
		return nil
	}

	if err := c.sub.Drain(); err != nil {
		return fmt.Errorf("drain trade consumer subscription: %w", err)
	}

	c.logger.Info("trade consumer stopped")
	return nil
}

// handleMessage processes a single NATS message from the trade stream.
func (c *TradeConsumer) handleMessage(msg *nats.Msg) {
	ctx := context.Background()

	// Determine event type from subject (e.g. "trade.created", "trade.cancelled", "trade.amended").
	subject := msg.Subject
	parts := strings.SplitN(subject, ".", 2)
	if len(parts) < 2 {
		c.logger.Error("unexpected subject format", "subject", subject)
		// ACK to avoid re-delivery of malformed messages.
		_ = msg.Ack()
		return
	}
	eventType := parts[1] // "created", "cancelled", "amended"

	// Parse the trade event payload.
	var payload tradeEventPayload
	if err := json.Unmarshal(msg.Data, &payload); err != nil {
		c.logger.Error("failed to unmarshal trade event",
			"subject", subject,
			"error", err,
		)
		_ = msg.Ack()
		return
	}

	c.logger.Debug("received trade event",
		"subject", subject,
		"event_type", eventType,
		"trade_id", payload.TradeID,
	)

	var err error
	switch eventType {
	case "created":
		err = c.handleTradeCreated(ctx, &payload)
	case "cancelled":
		err = c.handleTradeCancelled(ctx, &payload)
	case "amended":
		err = c.handleTradeAmended(ctx, msg.Data, &payload)
	default:
		c.logger.Debug("ignoring unhandled trade event type",
			"event_type", eventType,
			"subject", subject,
		)
	}

	if err != nil {
		c.logger.Error("failed to process trade event",
			"subject", subject,
			"event_type", eventType,
			"trade_id", payload.TradeID,
			"error", err,
		)
		// NAK so the message gets redelivered.
		_ = msg.Nak()
		return
	}

	// ACK the message after successful processing.
	if err := msg.Ack(); err != nil {
		c.logger.Error("failed to ACK trade event",
			"subject", subject,
			"error", err,
		)
	}
}

// handleTradeCreated applies a new trade to the position.
func (c *TradeConsumer) handleTradeCreated(ctx context.Context, payload *tradeEventPayload) error {
	update, err := payloadToPositionUpdate(payload)
	if err != nil {
		return fmt.Errorf("parse trade.created payload: %w", err)
	}

	_, err = c.service.ApplyTrade(ctx, update)
	if err != nil {
		return fmt.Errorf("apply trade.created: %w", err)
	}

	return nil
}

// handleTradeCancelled reverses a trade by applying the opposite direction.
func (c *TradeConsumer) handleTradeCancelled(ctx context.Context, payload *tradeEventPayload) error {
	update, err := payloadToPositionUpdate(payload)
	if err != nil {
		return fmt.Errorf("parse trade.cancelled payload: %w", err)
	}

	// Reverse the direction to undo the trade's effect.
	if update.Direction == "buy" {
		update.Direction = "sell"
	} else {
		update.Direction = "buy"
	}

	_, err = c.service.ApplyTrade(ctx, update)
	if err != nil {
		return fmt.Errorf("apply trade.cancelled (reverse): %w", err)
	}

	return nil
}

// amendedTradePayload is used to parse the "Diff" field from an amended trade event.
// The diff contains old/new values for fields that changed.
type amendedTradeDiff struct {
	Quantity *struct {
		Old string `json:"old"`
		New string `json:"new"`
	} `json:"quantity"`
	Price *struct {
		Old string `json:"old"`
		New string `json:"new"`
	} `json:"price"`
}

// amendedTradeEvent represents the full amended trade event, including the diff.
type amendedTradeEvent struct {
	tradeEventPayload
	Diff json.RawMessage `json:"Diff"`
}

// handleTradeAmended computes the difference between the old and new trade values
// and applies an adjustment to the position.
//
// For quantity changes: we reverse the old quantity and apply the new quantity.
// For price changes with the same quantity: we reverse the old trade and apply the new one.
// This simplistic approach ensures correctness by undoing the old and redoing the new.
func (c *TradeConsumer) handleTradeAmended(ctx context.Context, rawData []byte, payload *tradeEventPayload) error {
	// For an amended trade, the safest approach is to reverse the old values
	// and apply the new values. The payload contains the NEW state of the trade.
	// We need to extract old values from the diff.

	// Try to parse the diff from the full event message.
	var fullEvent struct {
		Diff json.RawMessage `json:"Diff"`
	}

	// The diff may be embedded in the event or the payload itself may be the trade snapshot.
	// We try to parse it. If no diff is available, we fall back to just applying the new trade.
	var diff amendedTradeDiff
	hasDiff := false

	if err := json.Unmarshal(rawData, &fullEvent); err == nil && len(fullEvent.Diff) > 0 {
		if err := json.Unmarshal(fullEvent.Diff, &diff); err == nil {
			hasDiff = true
		}
	}

	newUpdate, err := payloadToPositionUpdate(payload)
	if err != nil {
		return fmt.Errorf("parse trade.amended payload: %w", err)
	}

	if hasDiff && (diff.Quantity != nil || diff.Price != nil) {
		// Reverse the old trade.
		oldUpdate := &domain.PositionUpdate{
			BookID:       newUpdate.BookID,
			InstrumentID: newUpdate.InstrumentID,
			Quantity:     newUpdate.Quantity,
			Price:        newUpdate.Price,
		}

		// Use old values from diff where available.
		if diff.Quantity != nil {
			oldQty, err := decimal.NewFromString(diff.Quantity.Old)
			if err == nil {
				oldUpdate.Quantity = oldQty
			}
		}
		if diff.Price != nil {
			oldPrice, err := decimal.NewFromString(diff.Price.Old)
			if err == nil {
				oldUpdate.Price = oldPrice
			}
		}

		// Reverse the old trade (opposite direction).
		if newUpdate.Direction == "buy" {
			oldUpdate.Direction = "sell"
		} else {
			oldUpdate.Direction = "buy"
		}

		if _, err := c.service.ApplyTrade(ctx, oldUpdate); err != nil {
			return fmt.Errorf("reverse old trade for amendment: %w", err)
		}

		// Apply the new trade.
		if _, err := c.service.ApplyTrade(ctx, newUpdate); err != nil {
			return fmt.Errorf("apply new trade for amendment: %w", err)
		}
	} else {
		// No diff or no relevant changes -- just apply the trade as-is.
		// This handles the case where the amendment didn't change quantity or price.
		if _, err := c.service.ApplyTrade(ctx, newUpdate); err != nil {
			return fmt.Errorf("apply trade.amended: %w", err)
		}
	}

	return nil
}

// payloadToPositionUpdate converts a trade event payload to a PositionUpdate.
func payloadToPositionUpdate(payload *tradeEventPayload) (*domain.PositionUpdate, error) {
	bookID, err := uuid.Parse(payload.BookID)
	if err != nil {
		return nil, fmt.Errorf("parse book_id %q: %w", payload.BookID, err)
	}

	instrumentID, err := uuid.Parse(payload.InstrumentID)
	if err != nil {
		return nil, fmt.Errorf("parse instrument_id %q: %w", payload.InstrumentID, err)
	}

	quantity, err := decimal.NewFromString(payload.Quantity)
	if err != nil {
		return nil, fmt.Errorf("parse quantity %q: %w", payload.Quantity, err)
	}

	price, err := decimal.NewFromString(payload.Price)
	if err != nil {
		return nil, fmt.Errorf("parse price %q: %w", payload.Price, err)
	}

	direction := strings.ToLower(payload.Direction)
	if direction != "buy" && direction != "sell" {
		return nil, fmt.Errorf("invalid direction %q", payload.Direction)
	}

	return &domain.PositionUpdate{
		BookID:       bookID,
		InstrumentID: instrumentID,
		Direction:    direction,
		Quantity:     quantity,
		Price:        price,
	}, nil
}
