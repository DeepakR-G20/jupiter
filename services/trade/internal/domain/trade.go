package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TradeStatus represents the lifecycle state of a trade.
type TradeStatus string

const (
	TradeStatusLive      TradeStatus = "live"
	TradeStatusAmended   TradeStatus = "amended"
	TradeStatusCancelled TradeStatus = "cancelled"
	TradeStatusExpired   TradeStatus = "expired"
	TradeStatusMatured   TradeStatus = "matured"
)

// ValidTradeStatuses contains all valid trade statuses for validation.
var ValidTradeStatuses = map[TradeStatus]bool{
	TradeStatusLive:      true,
	TradeStatusAmended:   true,
	TradeStatusCancelled: true,
	TradeStatusExpired:   true,
	TradeStatusMatured:   true,
}

// Direction represents the trade direction.
type Direction string

const (
	DirectionBuy  Direction = "buy"
	DirectionSell Direction = "sell"
)

// ValidDirections contains all valid directions for validation.
var ValidDirections = map[Direction]bool{
	DirectionBuy:  true,
	DirectionSell: true,
}

// Trade represents a financial trade in the system.
type Trade struct {
	TradeID         uuid.UUID
	ExternalTradeID string
	BookID          uuid.UUID
	InstrumentID    uuid.UUID
	TradeStatus     TradeStatus
	Direction       Direction
	Quantity        decimal.Decimal
	Price           decimal.Decimal
	Notional        decimal.Decimal
	TradeDate       time.Time
	SettlementDate  *time.Time
	Counterparty    string
	Venue           string
	Commission      decimal.Decimal
	Fees            decimal.Decimal
	TraderID        uuid.UUID
	StrategyTag     string
	Notes           string
	Version         int
	LatestEventID   uuid.UUID
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// TradeFilter holds filter criteria for listing trades.
type TradeFilter struct {
	BookID       *uuid.UUID
	InstrumentID *uuid.UUID
	TradeStatus  *TradeStatus
	Direction    *Direction
	TraderID     *uuid.UUID
	Counterparty *string
	Venue        *string
	StrategyTag  *string
	FromDate     *time.Time
	ToDate       *time.Time
	Limit        int
	Offset       int
}

// CreateTradeRequest contains the data needed to create a new trade.
type CreateTradeRequest struct {
	ExternalTradeID string
	BookID          uuid.UUID
	InstrumentID    uuid.UUID
	Direction       Direction
	Quantity        decimal.Decimal
	Price           decimal.Decimal
	TradeDate       time.Time
	SettlementDate  *time.Time
	Counterparty    string
	Venue           string
	Commission      decimal.Decimal
	Fees            decimal.Decimal
	TraderID        uuid.UUID
	StrategyTag     string
	Notes           string
	ActorID         uuid.UUID
	ActorIP         string
}

// AmendTradeRequest contains the data needed to amend an existing trade.
type AmendTradeRequest struct {
	TradeID        uuid.UUID
	Quantity       *decimal.Decimal
	Price          *decimal.Decimal
	SettlementDate *time.Time
	Counterparty   *string
	Venue          *string
	Commission     *decimal.Decimal
	Fees           *decimal.Decimal
	StrategyTag    *string
	Notes          *string
	Reason         string
	ActorID        uuid.UUID
	ActorIP        string
}
