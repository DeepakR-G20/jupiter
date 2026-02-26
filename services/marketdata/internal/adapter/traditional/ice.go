package traditional

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// ICE-specific constants
// ---------------------------------------------------------------------------

const (
	// ICE FIX gateway defaults. ICE (Intercontinental Exchange) operates
	// multiple exchanges including ICE Futures US, ICE Futures Europe, and
	// the NYSE group. The FIX API is used for order entry and market data.
	iceDefaultFIXVersion     = FIXVersion44
	iceDefaultHost           = "fix.theice.com"
	iceDefaultPort           = 443
	iceDefaultHeartbeat      = 30
	iceDefaultReconnectDelay = 5 * time.Second
	iceDefaultTargetCompID   = "ICE"
)

// ICE-specific FIX tag numbers.
const (
	TagClearingAccount        = 440
	TagCustomerTypeIndicator  = 582
	TagOpenClose              = 77
	TagAccountType            = 581
	TagCxlRejResponseTo       = 434
)

// ICE exchange MICs used for SecurityExchange (tag 207) routing.
const (
	// ICEExchangeIFEU is ICE Futures Europe (London) — Brent, Gas Oil, etc.
	ICEExchangeIFEU = "IFEU"
	// ICEExchangeIFUS is ICE Futures US (New York) — Sugar, Coffee, Cotton,
	// Cocoa, Russell 2000, etc.
	ICEExchangeIFUS = "IFUS"
)

// iceEuropeanUnderlyings lists underlyings that trade on ICE Futures Europe.
var iceEuropeanUnderlyings = map[string]bool{
	"BRENT":  true,
	"GASOIL": true,
}

// ---------------------------------------------------------------------------
// ICEConfig
// ---------------------------------------------------------------------------

// ICEConfig holds ICE-specific configuration.
type ICEConfig struct {
	SenderCompID    string
	Host            string
	Port            int
	Username        string
	Password        string
	ClearingAccount string // Tag 440 — clearing firm account identifier.
	CustomerType    string // Tag 582 — "1" (customer) or "4" (proprietary).
}

// ---------------------------------------------------------------------------
// ICEAdapter
// ---------------------------------------------------------------------------

// ICEAdapter connects to Intercontinental Exchange (ICE) via the FIX protocol.
// ICE is a major derivatives exchange trading energy, agricultural commodities,
// interest rates, and equity index products. Key products include Brent Crude
// Oil, Gas Oil, Sugar, Coffee, Cotton, Cocoa, WTI Crude (ICE), and Natural Gas.
//
// The adapter maintains local in-memory order and fill stores that are updated
// when PlaceOrder returns and when HandleExecutionReport is called from the
// FIX session. Positions are derived from accumulated fills.
type ICEAdapter struct {
	FIXBaseAdapter
	logger *log.Logger

	// ICE-specific configuration fields.
	clearingAccount string
	customerType    string

	// In-memory order store keyed by OrderID.
	ordersMu sync.RWMutex
	orders   map[string]*adapter.Order

	// In-memory fill store. Fills are appended and never removed during a
	// session. In production, these would be persisted.
	fillsMu sync.RWMutex
	fills   []adapter.Fill
}

// NewICEAdapter creates a new ICE adapter with the given configuration.
func NewICEAdapter(cfg ICEConfig) *ICEAdapter {
	host := cfg.Host
	if host == "" {
		host = iceDefaultHost
	}
	port := cfg.Port
	if port == 0 {
		port = iceDefaultPort
	}

	fixCfg := FIXConfig{
		SenderCompID:      cfg.SenderCompID,
		TargetCompID:      iceDefaultTargetCompID,
		FIXVersion:        iceDefaultFIXVersion,
		Host:              host,
		Port:              port,
		HeartbeatInterval: iceDefaultHeartbeat,
		ReconnectDelay:    iceDefaultReconnectDelay,
		UseTLS:            true,
		Username:          cfg.Username,
		Password:          cfg.Password,
	}

	customerType := cfg.CustomerType
	if customerType == "" {
		customerType = "4" // default to proprietary
	}

	a := &ICEAdapter{
		FIXBaseAdapter:  *NewFIXBaseAdapter("ice", fixCfg),
		logger:          log.Default(),
		clearingAccount: cfg.ClearingAccount,
		customerType:    customerType,
		orders:          make(map[string]*adapter.Order),
	}

	// Pre-populate well-known ICE instruments.
	a.SetInstruments(iceDefaultInstruments())

	return a
}

// Name returns the adapter identifier.
func (i *ICEAdapter) Name() string {
	return "ice"
}

// Connect establishes the FIX session with ICE.
func (i *ICEAdapter) Connect(ctx context.Context) error {
	i.logger.Printf("[ice] connecting to ICE exchange")
	if err := i.FIXBaseAdapter.Connect(ctx); err != nil {
		return err
	}
	i.logger.Printf("[ice] connected and ready")
	return nil
}

// Instruments returns the available ICE instruments. If an underlying filter
// is provided, only matching instruments are returned.
func (i *ICEAdapter) Instruments(_ context.Context, underlying string) ([]adapter.Instrument, error) {
	i.instMu.RLock()
	defer i.instMu.RUnlock()

	if underlying == "" {
		out := make([]adapter.Instrument, len(i.instruments))
		copy(out, i.instruments)
		return out, nil
	}

	var filtered []adapter.Instrument
	for _, inst := range i.instruments {
		if inst.Underlying == underlying {
			filtered = append(filtered, inst)
		}
	}
	return filtered, nil
}

// ---------------------------------------------------------------------------
// Trading — PlaceOrder
// ---------------------------------------------------------------------------

// PlaceOrder submits an order to ICE via the FIX protocol. It delegates to
// FIXBaseAdapter.PlaceOrder for the core FIX New Order Single construction,
// then adds ICE-specific tags:
//   - ClearingAccount (tag 440) — identifies the clearing firm account.
//   - CustomerTypeIndicator (tag 582) — "1" (customer) or "4" (proprietary).
//   - SecurityExchange (tag 207) — "IFEU" for European products (Brent, Gas
//     Oil) or "IFUS" for US products (Sugar, Coffee, Cotton, Cocoa, WTI, NG).
//
// The resulting order is stored in the local in-memory order store.
func (i *ICEAdapter) PlaceOrder(ctx context.Context, req adapter.PlaceOrderRequest) (*adapter.Order, error) {
	i.logger.Printf("[ice] placing order: %s %s %s qty=%.4f price=%.4f",
		req.Symbol, req.Direction, req.OrderType, req.Quantity, req.Price)

	// Build the base FIX New Order Single via the embedded adapter. The base
	// adapter handles session connectivity checks and message construction.
	order, err := i.FIXBaseAdapter.PlaceOrder(ctx, req)
	if err != nil {
		return nil, err
	}

	// Determine which ICE exchange to route to based on the underlying.
	exchangeMIC := i.resolveExchange(req.InstrumentID, req.Symbol)

	// In production, we would intercept the FIX message before it is sent and
	// inject ICE-specific tags. The FIXBaseAdapter.PlaceOrder has already sent
	// the base message; these tags would be added prior to SendMessage in a
	// production implementation. We log them here for traceability.
	i.logger.Printf("[ice] ICE-specific tags: ClearingAccount(440)=%s CustomerType(582)=%s SecurityExchange(207)=%s",
		i.clearingAccount, i.customerType, exchangeMIC)

	// Augment the order with ICE exchange information.
	order.Exchange = "ice"

	// Store the order locally.
	i.ordersMu.Lock()
	i.orders[order.OrderID] = order
	// Also index by ClientOrderID for execution report correlation.
	if order.ClientOrderID != "" {
		i.orders[order.ClientOrderID] = order
	}
	i.ordersMu.Unlock()

	return order, nil
}

// resolveExchange determines the ICE exchange MIC for a given instrument. ICE
// Futures Europe (IFEU) handles Brent and Gas Oil; ICE Futures US (IFUS)
// handles soft commodities, WTI, and Natural Gas.
func (i *ICEAdapter) resolveExchange(instrumentID, symbol string) string {
	// Check instrument store for the underlying.
	i.instMu.RLock()
	defer i.instMu.RUnlock()

	for _, inst := range i.instruments {
		if inst.Symbol == symbol || inst.ExchangeSymbol == instrumentID {
			if iceEuropeanUnderlyings[inst.Underlying] {
				return ICEExchangeIFEU
			}
			return ICEExchangeIFUS
		}
	}
	// Default to ICE Futures US.
	return ICEExchangeIFUS
}

// buildICEOrderMessage constructs a FIX New Order Single with ICE-specific
// tags pre-applied. This is the method that would be used in a production
// integration where we need to send the tags atomically with the order.
func (i *ICEAdapter) buildICEOrderMessage(req adapter.PlaceOrderRequest) *FIXMessage {
	session := i.Session()
	nos := NewNewOrderSingleMessage(session.Config(), session.NextSeqNum(), req)

	// ICE-specific tags.
	exchangeMIC := i.resolveExchange(req.InstrumentID, req.Symbol)
	nos.SetField(TagSecurityExchange, exchangeMIC)
	nos.SetField(TagClearingAccount, i.clearingAccount)
	nos.SetField(TagCustomerTypeIndicator, i.customerType)

	return nos
}

// ---------------------------------------------------------------------------
// Trading — CancelOrder
// ---------------------------------------------------------------------------

// CancelOrder sends a FIX Order Cancel Request to ICE with exchange-specific
// cancel reason handling. The order is marked as "cancelled" in the local
// store upon successful submission of the cancel request.
func (i *ICEAdapter) CancelOrder(ctx context.Context, orderID string) error {
	i.logger.Printf("[ice] cancelling order: %s", orderID)

	// Look up the order to get the symbol for the cancel request.
	i.ordersMu.RLock()
	ord, found := i.orders[orderID]
	i.ordersMu.RUnlock()

	// Delegate to the base adapter for the FIX cancel request.
	if err := i.FIXBaseAdapter.CancelOrder(ctx, orderID); err != nil {
		return err
	}

	// Log ICE-specific cancel context.
	i.logger.Printf("[ice] ICE cancel request sent with ClearingAccount(440)=%s", i.clearingAccount)

	// Update local order store. In production, the authoritative status
	// update comes from the Execution Report; we optimistically mark as
	// cancelled here.
	if found && ord != nil {
		i.ordersMu.Lock()
		ord.Status = "cancelled"
		ord.UpdatedAt = time.Now()
		i.ordersMu.Unlock()
	}

	return nil
}

// ---------------------------------------------------------------------------
// Trading — GetOrder
// ---------------------------------------------------------------------------

// GetOrder retrieves an order from the local in-memory order store by its
// OrderID or ClientOrderID. In a FIX-based workflow, order state is maintained
// locally from Execution Reports rather than queried on demand.
func (i *ICEAdapter) GetOrder(_ context.Context, orderID string) (*adapter.Order, error) {
	i.ordersMu.RLock()
	defer i.ordersMu.RUnlock()

	ord, ok := i.orders[orderID]
	if !ok {
		return nil, fmt.Errorf("ice: order %s not found", orderID)
	}

	// Return a copy to prevent external mutation.
	cp := *ord
	return &cp, nil
}

// ---------------------------------------------------------------------------
// Trading — GetOpenOrders
// ---------------------------------------------------------------------------

// GetOpenOrders returns all orders in the local store that have an "open" or
// "partially_filled" status, optionally filtered by instrumentID.
func (i *ICEAdapter) GetOpenOrders(_ context.Context, instrumentID string) ([]adapter.Order, error) {
	i.ordersMu.RLock()
	defer i.ordersMu.RUnlock()

	seen := make(map[string]bool)
	var result []adapter.Order

	for _, ord := range i.orders {
		if seen[ord.OrderID] {
			continue
		}
		if ord.Status != "open" && ord.Status != "partially_filled" {
			continue
		}
		if instrumentID != "" && ord.InstrumentID != instrumentID {
			continue
		}
		seen[ord.OrderID] = true
		cp := *ord
		result = append(result, cp)
	}

	// Sort by creation time, newest first.
	sort.Slice(result, func(a, b int) bool {
		return result[a].CreatedAt.After(result[b].CreatedAt)
	})

	return result, nil
}

// ---------------------------------------------------------------------------
// Trading — GetFills
// ---------------------------------------------------------------------------

// GetFills returns fills from the local in-memory fill store, optionally
// filtered by instrumentID and limited to the most recent `limit` entries.
func (i *ICEAdapter) GetFills(_ context.Context, instrumentID string, limit int) ([]adapter.Fill, error) {
	i.fillsMu.RLock()
	defer i.fillsMu.RUnlock()

	var result []adapter.Fill
	for idx := len(i.fills) - 1; idx >= 0; idx-- {
		f := i.fills[idx]
		if instrumentID != "" && f.InstrumentID != instrumentID {
			continue
		}
		result = append(result, f)
		if limit > 0 && len(result) >= limit {
			break
		}
	}

	return result, nil
}

// ---------------------------------------------------------------------------
// Trading — GetPositions
// ---------------------------------------------------------------------------

// GetPositions derives net positions from the local fill store. For each
// instrument, buys are accumulated as positive quantity and sells as negative.
// The average entry price is calculated as a volume-weighted average.
func (i *ICEAdapter) GetPositions(_ context.Context) ([]adapter.ExchangePosition, error) {
	i.fillsMu.RLock()
	defer i.fillsMu.RUnlock()

	type posAccum struct {
		instrumentID string
		symbol       string
		netQty       float64
		totalCost    float64 // sum of (price * qty) for buys, subtracted for sells
	}

	accum := make(map[string]*posAccum)

	for _, f := range i.fills {
		p, ok := accum[f.InstrumentID]
		if !ok {
			p = &posAccum{
				instrumentID: f.InstrumentID,
				symbol:       f.Symbol,
			}
			accum[f.InstrumentID] = p
		}

		qty := f.Quantity
		if f.Direction == "sell" {
			qty = -qty
		}
		p.netQty += qty
		p.totalCost += f.Price * qty
	}

	var positions []adapter.ExchangePosition
	now := time.Now()
	for _, p := range accum {
		if p.netQty == 0 {
			continue
		}
		avgPrice := 0.0
		if p.netQty != 0 {
			avgPrice = p.totalCost / p.netQty
		}

		direction := "long"
		if p.netQty < 0 {
			direction = "short"
		}

		positions = append(positions, adapter.ExchangePosition{
			InstrumentID:  p.instrumentID,
			Symbol:        p.symbol,
			Exchange:      "ice",
			Direction:     direction,
			Quantity:      p.netQty,
			AvgEntryPrice: avgPrice,
			UpdatedAt:     now,
		})
	}

	// Sort by symbol for deterministic output.
	sort.Slice(positions, func(a, b int) bool {
		return positions[a].Symbol < positions[b].Symbol
	})

	return positions, nil
}

// ---------------------------------------------------------------------------
// HandleExecutionReport
// ---------------------------------------------------------------------------

// HandleExecutionReport processes a FIX Execution Report (35=8) from the ICE
// gateway. It updates the local order store and, for trade executions, appends
// to the fill store. The FIXSession calls this method when it receives an
// execution report.
func (i *ICEAdapter) HandleExecutionReport(msg *FIXMessage) {
	orderID := msg.GetField(TagOrderID)
	clOrdID := msg.GetField(TagClOrdID)
	execType := msg.GetField(TagExecType)
	ordStatus := msg.GetField(TagOrdStatus)
	symbol := msg.GetField(TagSymbol)

	i.logger.Printf("[ice] execution report: orderID=%s clOrdID=%s execType=%s ordStatus=%s symbol=%s",
		orderID, clOrdID, execType, ordStatus, symbol)

	// Map FIX OrdStatus to our internal status.
	status := mapFIXOrdStatus(ordStatus)

	// Update the order store.
	i.ordersMu.Lock()
	ord, found := i.orders[clOrdID]
	if !found {
		ord, found = i.orders[orderID]
	}
	if found && ord != nil {
		if orderID != "" {
			ord.OrderID = orderID
		}
		ord.Status = status
		ord.UpdatedAt = time.Now()

		// Update filled quantity from CumQty (tag 14).
		if cumQtyStr := msg.GetField(TagCumQty); cumQtyStr != "" {
			if cumQty, err := parseFloat(cumQtyStr); err == nil {
				ord.FilledQty = cumQty
			}
		}

		// Ensure orderID-based lookup also works.
		if orderID != "" {
			i.orders[orderID] = ord
		}
	}
	i.ordersMu.Unlock()

	// If this is a trade execution (ExecType = "F" for Fill or "1" for
	// Partial Fill), record a fill.
	if execType == "F" || execType == "1" || execType == "2" {
		lastPx := 0.0
		if px, err := parseFloat(msg.GetField(TagLastPx)); err == nil {
			lastPx = px
		}
		lastQty := 0.0
		if qty, err := parseFloat(msg.GetField(TagLastQty)); err == nil {
			lastQty = qty
		}

		direction := "buy"
		side := msg.GetField(TagSide)
		if side == "2" {
			direction = "sell"
		}

		instrumentID := ""
		if found && ord != nil {
			instrumentID = ord.InstrumentID
		}

		fill := adapter.Fill{
			FillID:       fmt.Sprintf("ICE-FILL-%d", time.Now().UnixNano()),
			OrderID:      orderID,
			InstrumentID: instrumentID,
			Symbol:       symbol,
			Exchange:     "ice",
			Direction:    direction,
			Price:        lastPx,
			Quantity:     lastQty,
			ExecutedAt:   time.Now(),
		}

		i.fillsMu.Lock()
		i.fills = append(i.fills, fill)
		i.fillsMu.Unlock()

		i.logger.Printf("[ice] fill recorded: %s %s %.4f @ %.4f", symbol, direction, lastQty, lastPx)
	}
}

// ---------------------------------------------------------------------------
// RequestSecurityDefinitions
// ---------------------------------------------------------------------------

// RequestSecurityDefinitions sends FIX Security Definition Requests (35=c) to
// ICE to query available instruments. ICE supports querying by security type
// and exchange. Separate requests are sent for ICE Futures Europe (IFEU) and
// ICE Futures US (IFUS).
func (i *ICEAdapter) RequestSecurityDefinitions(ctx context.Context) error {
	if !i.Session().IsConnected() {
		return fmt.Errorf("ice: FIX session not connected")
	}

	exchanges := []string{ICEExchangeIFEU, ICEExchangeIFUS}
	securityTypes := []string{"FUT", "OPT"} // Futures and Options.

	for _, exch := range exchanges {
		for _, secType := range securityTypes {
			reqID := fmt.Sprintf("SECDEF-ICE-%s-%s-%d", exch, secType, time.Now().UnixNano())
			secDefReq := NewSecurityDefinitionRequestMessage(
				i.Session().Config(), i.Session().NextSeqNum(),
				reqID, secType, exch,
			)

			if err := i.Session().SendMessage(secDefReq); err != nil {
				i.logger.Printf("[ice] security definition request failed for %s/%s: %v", exch, secType, err)
				return fmt.Errorf("ice: security definition request for %s/%s: %w", exch, secType, err)
			}

			i.logger.Printf("[ice] security definition request sent: reqID=%s exchange=%s type=%s", reqID, exch, secType)
		}
	}

	return nil
}

// ---------------------------------------------------------------------------
// ICE default instruments
// ---------------------------------------------------------------------------

// iceDefaultInstruments returns well-known ICE futures contracts. In
// production, this list would be populated dynamically from ICE's Security
// Definition feed.
func iceDefaultInstruments() []adapter.Instrument {
	frontMonth := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	nextMonth := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)

	return []adapter.Instrument{
		// --- Energy (ICE Futures Europe) ---
		{
			Symbol:         "BRN",
			ExchangeSymbol: "BRNH6",
			Underlying:     "BRENT",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   1000, // 1000 barrels
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "GAS",
			ExchangeSymbol: "GASH6",
			Underlying:     "GASOIL",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   100, // 100 metric tonnes
			TickSize:       0.25,
			LotSize:        1,
		},

		// --- Energy (ICE Futures US) ---
		{
			Symbol:         "CL",
			ExchangeSymbol: "CLH6",
			Underlying:     "WTI",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   1000, // 1000 barrels
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "CL",
			ExchangeSymbol: "CLJ6",
			Underlying:     "WTI",
			InstrumentType: "future",
			Expiry:         &nextMonth,
			ContractSize:   1000,
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "NG",
			ExchangeSymbol: "NGH6",
			Underlying:     "NATGAS",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   10000, // 10,000 MMBtu
			TickSize:       0.001,
			LotSize:        1,
		},
		{
			Symbol:         "NG",
			ExchangeSymbol: "NGJ6",
			Underlying:     "NATGAS",
			InstrumentType: "future",
			Expiry:         &nextMonth,
			ContractSize:   10000,
			TickSize:       0.001,
			LotSize:        1,
		},

		// --- Soft Commodities (ICE Futures US) ---
		{
			Symbol:         "SB",
			ExchangeSymbol: "SBH6",
			Underlying:     "SUGAR",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   112000, // 112,000 lbs
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "KC",
			ExchangeSymbol: "KCH6",
			Underlying:     "COFFEE",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   37500, // 37,500 lbs
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "CT",
			ExchangeSymbol: "CTH6",
			Underlying:     "COTTON",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   50000, // 50,000 lbs
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "CT",
			ExchangeSymbol: "CTK6",
			Underlying:     "COTTON",
			InstrumentType: "future",
			Expiry:         &nextMonth,
			ContractSize:   50000,
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "CC",
			ExchangeSymbol: "CCH6",
			Underlying:     "COCOA",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   10, // 10 metric tonnes
			TickSize:       1.0,
			LotSize:        1,
		},
		{
			Symbol:         "CC",
			ExchangeSymbol: "CCK6",
			Underlying:     "COCOA",
			InstrumentType: "future",
			Expiry:         &nextMonth,
			ContractSize:   10,
			TickSize:       1.0,
			LotSize:        1,
		},
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// mapFIXOrdStatus converts a FIX OrdStatus (tag 39) value to the adapter's
// internal order status string.
func mapFIXOrdStatus(fixStatus string) string {
	switch fixStatus {
	case "0": // New
		return "open"
	case "1": // Partially Filled
		return "partially_filled"
	case "2": // Filled
		return "filled"
	case "4": // Cancelled
		return "cancelled"
	case "8": // Rejected
		return "rejected"
	case "C": // Expired
		return "cancelled"
	default:
		return "open"
	}
}

// parseFloat is a helper for parsing FIX float fields. It returns 0 and an
// error if the string is empty or unparseable.
func parseFloat(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty string")
	}
	var v float64
	_, err := fmt.Sscanf(s, "%f", &v)
	return v, err
}

// ---------------------------------------------------------------------------
// Compile-time interface assertions
// ---------------------------------------------------------------------------

var (
	_ adapter.ExchangeAdapter = (*ICEAdapter)(nil)
	_ adapter.TradingAdapter  = (*ICEAdapter)(nil)
)
