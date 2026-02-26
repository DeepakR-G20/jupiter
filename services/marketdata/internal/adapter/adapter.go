package adapter

import (
	"context"
	"time"
)

// MarketTick represents a single normalized market data tick from any exchange.
type MarketTick struct {
	InstrumentID string
	Symbol       string
	Exchange     string
	Timestamp    time.Time
	BidPrice     *float64
	AskPrice     *float64
	LastPrice    *float64
	MarkPrice    *float64
	IndexPrice   *float64
	BidSize      *float64
	AskSize      *float64
	LastSize     *float64
	Volume24h    *float64
	OpenInterest *float64
	ImpliedVol   *float64
}

// Instrument describes a tradable instrument on an exchange.
type Instrument struct {
	Symbol         string
	ExchangeSymbol string
	Underlying     string
	InstrumentType string // "perpetual", "future", "option", "spot"
	OptionType     string // "call", "put", or ""
	Strike         float64
	Expiry         *time.Time
	ContractSize   float64
	TickSize       float64
	LotSize        float64
}

// ExchangeAdapter is the interface every exchange connector must implement.
type ExchangeAdapter interface {
	// Name returns a unique identifier for this adapter (e.g. "deribit", "binance").
	Name() string
	// Connect establishes the connection to the exchange.
	Connect(ctx context.Context) error
	// Disconnect tears down the connection.
	Disconnect(ctx context.Context) error
	// Instruments fetches available instruments, optionally filtered by underlying.
	Instruments(ctx context.Context, underlying string) ([]Instrument, error)
	// SubscribeMarketData begins streaming ticks for the given symbols into out.
	SubscribeMarketData(ctx context.Context, symbols []string, out chan<- MarketTick) error
	// UnsubscribeMarketData stops streaming for the given symbols.
	UnsubscribeMarketData(ctx context.Context, symbols []string) error
}
