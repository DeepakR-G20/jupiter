package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Instrument represents a financial instrument that can be traded.
type Instrument struct {
	InstrumentID   uuid.UUID
	Symbol         string
	Underlying     string
	AssetClass     string
	InstrumentType string
	OptionType     *string
	Strike         *decimal.Decimal
	Expiry         *time.Time
	ExerciseStyle  *string
	DeliveryDate   *time.Time
	ContractSize   decimal.Decimal
	SettlementCcy  string
	QuoteCcy       string
	BaseCcy        string
	Exchange       string
	ExchangeSymbol string
	TickSize       *decimal.Decimal
	LotSize        *decimal.Decimal
	MinOrderSize   *decimal.Decimal
	IsActive       bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// InstrumentFilter holds filter criteria for listing instruments.
type InstrumentFilter struct {
	AssetClass     *string
	InstrumentType *string
	Exchange       *string
	IsActive       *bool
	Underlying     *string
	Limit          int
	Offset         int
}
