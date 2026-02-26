package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/jupiter-trading/jupiter/services/position/internal/domain"
	"github.com/jupiter-trading/jupiter/services/position/internal/repository"
)

// EventPublisher is the interface that the service uses to publish position
// update events after a position is modified.
type EventPublisher interface {
	PublishPositionUpdate(ctx context.Context, position *domain.Position) error
}

// PositionService implements the core position calculation operations.
type PositionService struct {
	repo      *repository.PositionRepository
	publisher EventPublisher
	logger    *slog.Logger
}

// NewPositionService creates a new PositionService.
func NewPositionService(
	repo *repository.PositionRepository,
	publisher EventPublisher,
	logger *slog.Logger,
) *PositionService {
	return &PositionService{
		repo:      repo,
		publisher: publisher,
		logger:    logger,
	}
}

// ApplyTrade applies a trade to the position for the given book and instrument.
//
// Position update logic:
//   - BUY:  new_qty = old_qty + trade_qty
//   - SELL: new_qty = old_qty - trade_qty
//
// If the trade increases the absolute position (same direction as existing),
// we update the average entry price using a weighted average.
// If the trade reduces/closes the position (opposite direction), we realise P&L.
//
// Realized P&L = (trade_price - avg_entry_price) * qty_closed
// where qty_closed is the quantity that actually closes part of the existing position.
// For short positions being closed by buys, the sign is inverted:
// Realized P&L = (avg_entry_price - trade_price) * qty_closed
func (s *PositionService) ApplyTrade(ctx context.Context, update *domain.PositionUpdate) (*domain.Position, error) {
	if update.BookID == uuid.Nil {
		return nil, fmt.Errorf("book_id is required")
	}
	if update.InstrumentID == uuid.Nil {
		return nil, fmt.Errorf("instrument_id is required")
	}

	dir := strings.ToLower(update.Direction)
	if dir != "buy" && dir != "sell" {
		return nil, fmt.Errorf("direction must be 'buy' or 'sell', got %q", update.Direction)
	}
	if update.Quantity.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("quantity must be positive")
	}
	if update.Price.LessThan(decimal.Zero) {
		return nil, fmt.Errorf("price must be non-negative")
	}

	// Load existing position; if none exists create a zero position.
	pos, err := s.repo.GetByBookAndInstrument(ctx, update.BookID, update.InstrumentID)
	if err != nil {
		return nil, fmt.Errorf("load position: %w", err)
	}

	if pos == nil {
		pos = &domain.Position{
			PositionID:    uuid.New(),
			BookID:        update.BookID,
			InstrumentID:  update.InstrumentID,
			NetQuantity:   decimal.Zero,
			AvgEntryPrice: decimal.Zero,
			RealizedPnl:   decimal.Zero,
			UpdatedAt:     time.Now().UTC(),
		}
	}

	// Determine the signed trade quantity.
	// BUY adds to net quantity; SELL subtracts.
	tradeQty := update.Quantity
	if dir == "sell" {
		tradeQty = tradeQty.Neg()
	}

	oldQty := pos.NetQuantity
	newQty := oldQty.Add(tradeQty)

	// Determine whether this trade is increasing or reducing the position.
	// "Increasing" means moving the position further in the same direction.
	// "Reducing" means moving the position towards zero or flipping.
	oldAbs := oldQty.Abs()
	newAbs := newQty.Abs()

	if oldQty.IsZero() {
		// No existing position -- this trade opens a new position.
		pos.AvgEntryPrice = update.Price
		pos.NetQuantity = newQty
	} else if sameSign(oldQty, tradeQty) {
		// Trade is in the same direction as existing position -- increasing position.
		// Update avg entry price using weighted average.
		// avg = (old_qty * old_avg + trade_qty_abs * trade_price) / new_qty_abs
		totalCost := oldAbs.Mul(pos.AvgEntryPrice).Add(update.Quantity.Mul(update.Price))
		pos.AvgEntryPrice = totalCost.Div(newAbs)
		pos.NetQuantity = newQty
	} else {
		// Trade is in the opposite direction -- reducing or flipping.
		// Determine how much of the trade closes existing position vs opens new.
		closingQty := decimal.Min(oldAbs, update.Quantity)

		// Realize P&L on the closing portion.
		// Long position closed by sell: PnL = (sell_price - avg_entry) * closing_qty
		// Short position closed by buy: PnL = (avg_entry - buy_price) * closing_qty
		var realizedPnl decimal.Decimal
		if oldQty.IsPositive() {
			// Was long, selling to close.
			realizedPnl = update.Price.Sub(pos.AvgEntryPrice).Mul(closingQty)
		} else {
			// Was short, buying to close.
			realizedPnl = pos.AvgEntryPrice.Sub(update.Price).Mul(closingQty)
		}
		pos.RealizedPnl = pos.RealizedPnl.Add(realizedPnl)

		pos.NetQuantity = newQty

		if newQty.IsZero() {
			// Position fully closed.
			pos.AvgEntryPrice = decimal.Zero
		} else if sameSign(oldQty, newQty) {
			// Partial reduction -- avg entry stays the same.
			// AvgEntryPrice does not change when reducing.
		} else {
			// Position flipped direction -- the excess is a new position at the trade price.
			pos.AvgEntryPrice = update.Price
		}
	}

	// Persist the updated position.
	if err := s.repo.Upsert(ctx, pos); err != nil {
		return nil, fmt.Errorf("upsert position: %w", err)
	}

	// Publish position update event asynchronously.
	go func() {
		if pubErr := s.publisher.PublishPositionUpdate(context.Background(), pos); pubErr != nil {
			s.logger.Error("failed to publish position.updated event",
				"position_id", pos.PositionID.String(),
				"book_id", pos.BookID.String(),
				"instrument_id", pos.InstrumentID.String(),
				"error", pubErr,
			)
		}
	}()

	s.logger.Info("trade applied to position",
		"position_id", pos.PositionID.String(),
		"book_id", pos.BookID.String(),
		"instrument_id", pos.InstrumentID.String(),
		"net_quantity", pos.NetQuantity.String(),
		"avg_entry_price", pos.AvgEntryPrice.String(),
		"realized_pnl", pos.RealizedPnl.String(),
	)

	return pos, nil
}

// GetPositionsByBook retrieves all positions for a given book.
func (s *PositionService) GetPositionsByBook(ctx context.Context, bookID uuid.UUID) ([]domain.Position, error) {
	positions, err := s.repo.ListByBook(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("get positions by book: %w", err)
	}
	return positions, nil
}

// GetAllPositions retrieves all positions across all books.
func (s *PositionService) GetAllPositions(ctx context.Context) ([]domain.Position, error) {
	positions, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("get all positions: %w", err)
	}
	return positions, nil
}

// sameSign returns true if both decimals have the same sign (both positive or both negative).
func sameSign(a, b decimal.Decimal) bool {
	return (a.IsPositive() && b.IsPositive()) || (a.IsNegative() && b.IsNegative())
}
