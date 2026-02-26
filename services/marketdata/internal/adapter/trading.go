package adapter

import (
	"context"
	"time"
)

// Order represents an order on an exchange.
type Order struct {
	OrderID       string
	ClientOrderID string
	InstrumentID  string
	Symbol        string
	Exchange      string
	Direction     string // "buy" or "sell"
	OrderType     string // "limit", "market", "stop_limit", "stop_market"
	Price         float64
	Quantity      float64
	FilledQty     float64
	Status        string // "open", "partially_filled", "filled", "cancelled", "rejected"
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Fill represents an executed fill on an exchange.
type Fill struct {
	FillID       string
	OrderID      string
	InstrumentID string
	Symbol       string
	Exchange     string
	Direction    string
	Price        float64
	Quantity     float64
	Fee          float64
	FeeCurrency  string
	ExecutedAt   time.Time
}

// ExchangePosition represents a position as reported by the exchange.
type ExchangePosition struct {
	InstrumentID  string
	Symbol        string
	Exchange      string
	Direction     string // "long", "short", or "both"
	Quantity      float64
	AvgEntryPrice float64
	MarkPrice     float64
	UnrealizedPnl float64
	RealizedPnl   float64
	Margin        float64
	Leverage      float64
	UpdatedAt     time.Time
}

// PlaceOrderRequest contains the parameters for placing an order.
type PlaceOrderRequest struct {
	InstrumentID  string
	Symbol        string
	Direction     string // "buy" or "sell"
	OrderType     string // "limit", "market"
	Price         float64
	Quantity      float64
	ClientOrderID string
	ReduceOnly    bool
	PostOnly      bool
	TimeInForce   string // "GTC", "IOC", "FOK"
}

// TradingAdapter extends ExchangeAdapter with order execution capabilities.
type TradingAdapter interface {
	ExchangeAdapter

	// PlaceOrder submits a new order to the exchange and returns the
	// resulting order with its exchange-assigned ID.
	PlaceOrder(ctx context.Context, req PlaceOrderRequest) (*Order, error)

	// CancelOrder cancels an open order by its exchange order ID.
	CancelOrder(ctx context.Context, orderID string) error

	// GetOrder retrieves the current state of an order by its exchange order ID.
	GetOrder(ctx context.Context, orderID string) (*Order, error)

	// GetOpenOrders returns all open orders for the given instrument.
	// Pass an empty instrumentID to retrieve open orders across all instruments.
	GetOpenOrders(ctx context.Context, instrumentID string) ([]Order, error)

	// GetFills returns recent fills (trades) for the given instrument,
	// limited to the most recent `limit` entries.
	GetFills(ctx context.Context, instrumentID string, limit int) ([]Fill, error)

	// GetPositions returns all current positions on the exchange.
	GetPositions(ctx context.Context) ([]ExchangePosition, error)
}
