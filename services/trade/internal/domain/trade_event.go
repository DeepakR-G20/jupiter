package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// EventType represents the type of trade event.
type EventType string

const (
	EventTypeTradeCreated   EventType = "trade.created"
	EventTypeTradeAmended   EventType = "trade.amended"
	EventTypeTradeCancelled EventType = "trade.cancelled"
	EventTypeTradeExpired   EventType = "trade.expired"
	EventTypeTradeMatured   EventType = "trade.matured"
)

// ValidEventTypes contains all valid event types.
var ValidEventTypes = map[EventType]bool{
	EventTypeTradeCreated:   true,
	EventTypeTradeAmended:   true,
	EventTypeTradeCancelled: true,
	EventTypeTradeExpired:   true,
	EventTypeTradeMatured:   true,
}

// TradeEvent represents an immutable record of a trade state change.
// Events form the source of truth; the trade table is a materialized view.
type TradeEvent struct {
	EventID      uuid.UUID
	TradeID      uuid.UUID
	EventType    EventType
	EventVersion int
	Payload      json.RawMessage // full trade snapshot at the time of event
	Diff         json.RawMessage // what changed relative to previous state
	ActorID      uuid.UUID
	ActorIP      string
	Reason       string
	CreatedAt    time.Time
}
