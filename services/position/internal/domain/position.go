package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Position represents a net position for a given book and instrument.
type Position struct {
	PositionID    uuid.UUID
	BookID        uuid.UUID
	InstrumentID  uuid.UUID
	NetQuantity   decimal.Decimal
	AvgEntryPrice decimal.Decimal
	RealizedPnl   decimal.Decimal
	UpdatedAt     time.Time
}

// PositionUpdate represents a trade that should be applied to a position.
type PositionUpdate struct {
	BookID       uuid.UUID
	InstrumentID uuid.UUID
	Direction    string // "buy" or "sell"
	Quantity     decimal.Decimal
	Price        decimal.Decimal
}
