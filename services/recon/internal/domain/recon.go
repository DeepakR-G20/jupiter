package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Break type constants identify the kind of discrepancy detected.
const (
	BreakTypeQuantityMismatch = "quantity_mismatch"
	BreakTypePriceMismatch    = "price_mismatch"
	BreakTypeMissingInternal  = "missing_internal"
	BreakTypeMissingExternal  = "missing_external"
)

// Break status constants track the lifecycle of a break.
const (
	BreakStatusOpen         = "open"
	BreakStatusResolved     = "resolved"
	BreakStatusAcknowledged = "acknowledged"
)

// Recon run status constants.
const (
	RunStatusRunning   = "running"
	RunStatusCompleted = "completed"
	RunStatusFailed    = "failed"
)

// ReconRun represents a single reconciliation run against an exchange.
type ReconRun struct {
	RunID            uuid.UUID
	Exchange         string
	BreaksFound      int
	PositionsMatched int
	Status           string
	StartedAt        time.Time
	CompletedAt      *time.Time
}

// Break represents a discrepancy detected during reconciliation between
// internal and external position data.
type Break struct {
	BreakID          uuid.UUID
	RunID            uuid.UUID
	Exchange         string
	InstrumentSymbol string
	BreakType        string
	InternalQuantity decimal.Decimal
	ExternalQuantity decimal.Decimal
	QuantityDiff     decimal.Decimal
	InternalPrice    decimal.Decimal
	ExternalPrice    decimal.Decimal
	Status           string
	Resolution       string
	ResolvedBy       string
	DetectedAt       time.Time
	ResolvedAt       *time.Time
}

// InternalPosition is a flattened view of a position joined with instrument data,
// used during reconciliation comparisons.
type InternalPosition struct {
	InstrumentSymbol string
	Exchange         string
	NetQuantity      decimal.Decimal
	AvgEntryPrice    decimal.Decimal
}

// ExternalPosition represents a position as reported by an external exchange.
type ExternalPosition struct {
	InstrumentSymbol string
	Exchange         string
	Quantity         decimal.Decimal
	Price            decimal.Decimal
}

// ExchangeReconStatus summarises the reconciliation state for a single exchange.
type ExchangeReconStatus struct {
	Exchange         string
	LastRecon        *time.Time
	PositionsMatched int
	OpenBreaks       int
	Status           string
}
