package normalizer

import (
	"strings"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// Normalizer ensures ticks from different exchanges are in a consistent format.
type Normalizer struct{}

// NewNormalizer creates a new Normalizer.
func NewNormalizer() *Normalizer {
	return &Normalizer{}
}

// Normalize takes a raw MarketTick and returns a cleaned, consistent version.
// It standardizes symbol naming and fills in missing fields where possible.
func (n *Normalizer) Normalize(tick *adapter.MarketTick) *adapter.MarketTick {
	out := *tick // shallow copy

	// Standardize symbol to uppercase, dash-separated.
	out.Symbol = standardizeSymbol(out.Symbol)
	out.InstrumentID = standardizeSymbol(out.InstrumentID)

	// Derive mark price from mid if missing.
	if out.MarkPrice == nil && out.BidPrice != nil && out.AskPrice != nil {
		mid := (*out.BidPrice + *out.AskPrice) / 2.0
		out.MarkPrice = &mid
	}

	// Derive last price from mid if missing.
	if out.LastPrice == nil && out.BidPrice != nil && out.AskPrice != nil {
		mid := (*out.BidPrice + *out.AskPrice) / 2.0
		out.LastPrice = &mid
	}

	return &out
}

// AssetClass returns the asset class string for a given exchange and symbol.
// This is used for NATS subject routing.
func (n *Normalizer) AssetClass(exchange, symbol string) string {
	switch strings.ToLower(exchange) {
	case "deribit", "binance":
		return "crypto"
	default:
		// For equities / FX / etc. that may be added later.
		if strings.Contains(strings.ToUpper(symbol), "USD") ||
			strings.Contains(strings.ToUpper(symbol), "EUR") ||
			strings.Contains(strings.ToUpper(symbol), "GBP") {
			return "fx"
		}
		return "equity"
	}
}

// standardizeSymbol cleans up a symbol string. Binance uses concatenated pairs
// like "BTCUSDT" while Deribit uses "BTC-PERPETUAL". We uppercase everything
// and leave the exchange-native format intact (no cross-exchange renaming) so
// that downstream consumers can still look them up on the source exchange.
func standardizeSymbol(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}
