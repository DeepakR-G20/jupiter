package crypto

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// Deribit response shapes for trading endpoints
// ---------------------------------------------------------------------------

// deribitOrder is the shape returned by Deribit for order-related endpoints.
type deribitOrder struct {
	OrderID            string  `json:"order_id"`
	Label              string  `json:"label"`
	InstrumentName     string  `json:"instrument_name"`
	Direction          string  `json:"direction"`
	OrderType          string  `json:"order_type"`
	Price              float64 `json:"price"`
	Amount             float64 `json:"amount"`
	FilledAmount       float64 `json:"filled_amount"`
	OrderState         string  `json:"order_state"`
	CreationTimestamp  int64   `json:"creation_timestamp"`
	LastUpdateTimestamp int64   `json:"last_update_timestamp"`
}

// deribitBuySellResult wraps the response from private/buy and private/sell
// which nest the order under an "order" key.
type deribitBuySellResult struct {
	Order  deribitOrder  `json:"order"`
	Trades []deribitTrade `json:"trades"`
}

// deribitTrade is the shape returned by Deribit for trade/fill endpoints.
type deribitTrade struct {
	TradeID        string  `json:"trade_id"`
	OrderID        string  `json:"order_id"`
	InstrumentName string  `json:"instrument_name"`
	Direction      string  `json:"direction"`
	Price          float64 `json:"price"`
	Amount         float64 `json:"amount"`
	Fee            float64 `json:"fee"`
	FeeCurrency    string  `json:"fee_currency"`
	Timestamp      int64   `json:"timestamp"`
}

// deribitUserTradesResult wraps the response from private/get_user_trades_by_instrument.
type deribitUserTradesResult struct {
	Trades  []deribitTrade `json:"trades"`
	HasMore bool           `json:"has_more"`
}

// deribitPosition is the shape returned by Deribit for position endpoints.
type deribitPosition struct {
	InstrumentName     string  `json:"instrument_name"`
	Direction          string  `json:"direction"`
	Size               float64 `json:"size"`
	AveragePrice       float64 `json:"average_price"`
	MarkPrice          float64 `json:"mark_price"`
	FloatingProfitLoss float64 `json:"floating_profit_loss"`
	RealizedProfitLoss float64 `json:"realized_profit_loss"`
	InitialMargin      float64 `json:"initial_margin"`
	Leverage           float64 `json:"leverage"`
	TotalProfitLoss    float64 `json:"total_profit_loss"`
}

// ---------------------------------------------------------------------------
// DeribitTradingAdapter
// ---------------------------------------------------------------------------

// DeribitTradingAdapter wraps DeribitAdapter and adds trading capabilities.
// It implements the adapter.TradingAdapter interface.
type DeribitTradingAdapter struct {
	*DeribitAdapter
}

// NewDeribitTradingAdapter creates a new trading adapter that wraps the given
// DeribitAdapter. The underlying adapter must already be configured with valid
// API credentials (apiKey and apiSecret) for private endpoints to work.
func NewDeribitTradingAdapter(base *DeribitAdapter) *DeribitTradingAdapter {
	return &DeribitTradingAdapter{DeribitAdapter: base}
}

// PlaceOrder submits a new order to Deribit using the private/buy or
// private/sell JSON-RPC method.
func (d *DeribitTradingAdapter) PlaceOrder(ctx context.Context, req adapter.PlaceOrderRequest) (*adapter.Order, error) {
	method := "private/buy"
	if req.Direction == "sell" {
		method = "private/sell"
	}

	params := map[string]interface{}{
		"instrument_name": req.InstrumentID,
		"amount":          req.Quantity,
		"type":            req.OrderType,
	}

	if req.OrderType == "limit" {
		params["price"] = req.Price
	}

	if req.ClientOrderID != "" {
		params["label"] = req.ClientOrderID
	}

	if req.ReduceOnly {
		params["reduce_only"] = true
	}

	if req.PostOnly {
		params["post_only"] = true
	}

	if req.TimeInForce != "" {
		params["time_in_force"] = req.TimeInForce
	}

	raw, err := d.call(ctx, method, params)
	if err != nil {
		return nil, fmt.Errorf("place order: %w", err)
	}
	if raw == nil {
		return nil, fmt.Errorf("place order: received nil response (check RPC error logs)")
	}

	var result deribitBuySellResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("unmarshal place order response: %w", err)
	}

	return mapDeribitOrder(&result.Order), nil
}

// CancelOrder cancels an open order on Deribit using private/cancel.
func (d *DeribitTradingAdapter) CancelOrder(ctx context.Context, orderID string) error {
	params := map[string]interface{}{
		"order_id": orderID,
	}

	raw, err := d.call(ctx, "private/cancel", params)
	if err != nil {
		return fmt.Errorf("cancel order: %w", err)
	}
	if raw == nil {
		return fmt.Errorf("cancel order: received nil response (check RPC error logs)")
	}

	return nil
}

// GetOrder retrieves the current state of an order from Deribit using
// private/get_order_state.
func (d *DeribitTradingAdapter) GetOrder(ctx context.Context, orderID string) (*adapter.Order, error) {
	params := map[string]interface{}{
		"order_id": orderID,
	}

	raw, err := d.call(ctx, "private/get_order_state", params)
	if err != nil {
		return nil, fmt.Errorf("get order: %w", err)
	}
	if raw == nil {
		return nil, fmt.Errorf("get order: received nil response (check RPC error logs)")
	}

	var order deribitOrder
	if err := json.Unmarshal(raw, &order); err != nil {
		return nil, fmt.Errorf("unmarshal order: %w", err)
	}

	return mapDeribitOrder(&order), nil
}

// GetOpenOrders returns all open orders for the given instrument from Deribit
// using private/get_open_orders_by_instrument.
func (d *DeribitTradingAdapter) GetOpenOrders(ctx context.Context, instrumentID string) ([]adapter.Order, error) {
	params := map[string]interface{}{
		"instrument_name": instrumentID,
	}

	raw, err := d.call(ctx, "private/get_open_orders_by_instrument", params)
	if err != nil {
		return nil, fmt.Errorf("get open orders: %w", err)
	}
	if raw == nil {
		return nil, fmt.Errorf("get open orders: received nil response (check RPC error logs)")
	}

	var orders []deribitOrder
	if err := json.Unmarshal(raw, &orders); err != nil {
		return nil, fmt.Errorf("unmarshal open orders: %w", err)
	}

	result := make([]adapter.Order, 0, len(orders))
	for i := range orders {
		result = append(result, *mapDeribitOrder(&orders[i]))
	}
	return result, nil
}

// GetFills returns recent fills (user trades) for the given instrument from
// Deribit using private/get_user_trades_by_instrument.
func (d *DeribitTradingAdapter) GetFills(ctx context.Context, instrumentID string, limit int) ([]adapter.Fill, error) {
	params := map[string]interface{}{
		"instrument_name": instrumentID,
		"count":           limit,
	}

	raw, err := d.call(ctx, "private/get_user_trades_by_instrument", params)
	if err != nil {
		return nil, fmt.Errorf("get fills: %w", err)
	}
	if raw == nil {
		return nil, fmt.Errorf("get fills: received nil response (check RPC error logs)")
	}

	var tradesResult deribitUserTradesResult
	if err := json.Unmarshal(raw, &tradesResult); err != nil {
		return nil, fmt.Errorf("unmarshal fills: %w", err)
	}

	result := make([]adapter.Fill, 0, len(tradesResult.Trades))
	for i := range tradesResult.Trades {
		result = append(result, *mapDeribitTrade(&tradesResult.Trades[i]))
	}
	return result, nil
}

// GetPositions returns all current positions from Deribit. It queries
// private/get_positions for each supported currency (BTC, ETH).
func (d *DeribitTradingAdapter) GetPositions(ctx context.Context) ([]adapter.ExchangePosition, error) {
	currencies := []string{"BTC", "ETH"}
	var allPositions []adapter.ExchangePosition

	for _, currency := range currencies {
		params := map[string]interface{}{
			"currency": currency,
		}

		raw, err := d.call(ctx, "private/get_positions", params)
		if err != nil {
			return nil, fmt.Errorf("get positions (%s): %w", currency, err)
		}
		if raw == nil {
			return nil, fmt.Errorf("get positions (%s): received nil response (check RPC error logs)", currency)
		}

		var positions []deribitPosition
		if err := json.Unmarshal(raw, &positions); err != nil {
			return nil, fmt.Errorf("unmarshal positions (%s): %w", currency, err)
		}

		for i := range positions {
			// Skip positions with zero size.
			if positions[i].Size == 0 {
				continue
			}
			allPositions = append(allPositions, *mapDeribitPosition(&positions[i]))
		}
	}

	return allPositions, nil
}

// ---------------------------------------------------------------------------
// Mapping helpers
// ---------------------------------------------------------------------------

// mapDeribitOrder converts a Deribit order response into the adapter Order type.
func mapDeribitOrder(o *deribitOrder) *adapter.Order {
	return &adapter.Order{
		OrderID:       o.OrderID,
		ClientOrderID: o.Label,
		InstrumentID:  o.InstrumentName,
		Symbol:        o.InstrumentName,
		Exchange:      "deribit",
		Direction:     o.Direction,
		OrderType:     o.OrderType,
		Price:         o.Price,
		Quantity:      o.Amount,
		FilledQty:     o.FilledAmount,
		Status:        mapDeribitOrderState(o.OrderState),
		CreatedAt:     time.UnixMilli(o.CreationTimestamp),
		UpdatedAt:     time.UnixMilli(o.LastUpdateTimestamp),
	}
}

// mapDeribitOrderState normalizes Deribit order states to adapter status values.
func mapDeribitOrderState(state string) string {
	switch state {
	case "open":
		return "open"
	case "filled":
		return "filled"
	case "rejected":
		return "rejected"
	case "cancelled":
		return "cancelled"
	case "untriggered":
		return "open"
	default:
		// Deribit may return "partially_filled" or other states.
		return state
	}
}

// mapDeribitTrade converts a Deribit trade response into the adapter Fill type.
func mapDeribitTrade(t *deribitTrade) *adapter.Fill {
	return &adapter.Fill{
		FillID:       t.TradeID,
		OrderID:      t.OrderID,
		InstrumentID: t.InstrumentName,
		Symbol:       t.InstrumentName,
		Exchange:     "deribit",
		Direction:    t.Direction,
		Price:        t.Price,
		Quantity:     t.Amount,
		Fee:          t.Fee,
		FeeCurrency:  t.FeeCurrency,
		ExecutedAt:   time.UnixMilli(t.Timestamp),
	}
}

// mapDeribitPosition converts a Deribit position response into the adapter
// ExchangePosition type.
func mapDeribitPosition(p *deribitPosition) *adapter.ExchangePosition {
	return &adapter.ExchangePosition{
		InstrumentID:  p.InstrumentName,
		Symbol:        p.InstrumentName,
		Exchange:      "deribit",
		Direction:     mapDeribitPositionDirection(p.Direction),
		Quantity:      p.Size,
		AvgEntryPrice: p.AveragePrice,
		MarkPrice:     p.MarkPrice,
		UnrealizedPnl: p.FloatingProfitLoss,
		RealizedPnl:   p.RealizedProfitLoss,
		Margin:        p.InitialMargin,
		Leverage:      p.Leverage,
		UpdatedAt:     time.Now(),
	}
}

// mapDeribitPositionDirection normalizes Deribit position direction strings.
// Deribit uses "buy" for long and "sell" for short.
func mapDeribitPositionDirection(direction string) string {
	switch direction {
	case "buy":
		return "long"
	case "sell":
		return "short"
	default:
		return direction
	}
}

// Compile-time assertion that DeribitTradingAdapter implements TradingAdapter.
var _ adapter.TradingAdapter = (*DeribitTradingAdapter)(nil)
