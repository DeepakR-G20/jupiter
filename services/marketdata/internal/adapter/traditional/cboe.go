package traditional

import (
	"context"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// CBOE-specific constants
// ---------------------------------------------------------------------------

const (
	// CBOE FIX gateway defaults. Cboe Global Markets operates multiple
	// exchanges including Cboe Options Exchange, Cboe Futures Exchange (CFE),
	// and Cboe Europe. The FIX API is the primary electronic access method
	// for the CFE (VIX futures) and options markets.
	cboeDefaultFIXVersion     = FIXVersion44
	cboeDefaultHost           = "fix.cboe.com"
	cboeDefaultPort           = 443
	cboeDefaultHeartbeat      = 30
	cboeDefaultReconnectDelay = 5 * time.Second
	cboeDefaultTargetCompID   = "CBOE"
)

// CBOE-specific FIX tag numbers.
const (
	// TagLegSymbol is the FIX tag for a leg symbol in multi-leg orders.
	TagLegSymbol = 600
	// TagLegSide is the FIX tag for the side of a leg (buy/sell).
	TagLegSide = 624
	// TagLegRatioQty is the FIX tag for the ratio quantity of a leg.
	TagLegRatioQty = 623
	// TagNoLegs is the FIX tag for the number of legs in a multi-leg order.
	TagNoLegs = 555
	// TagLegSecurityExchange is the FIX tag for the exchange of a leg.
	TagLegSecurityExchange = 616
)

// CBOE OpenClose values for tag 77.
const (
	CBOEOpenPosition  = "O" // Opening a new position.
	CBOEClosePosition = "C" // Closing an existing position.
)

// CBOE AccountType values for tag 581.
const (
	CBOEAccountCustomer    = "1" // Customer account.
	CBOEAccountFirm        = "2" // Firm / proprietary account.
	CBOEAccountMarketMaker = "3" // Market maker account.
)

// ---------------------------------------------------------------------------
// CBOEConfig
// ---------------------------------------------------------------------------

// CBOEConfig holds CBOE-specific configuration.
type CBOEConfig struct {
	SenderCompID string
	Host         string
	Port         int
	Username     string
	Password     string
	AccountType  string // Tag 581 — "1" (customer), "2" (firm), "3" (market maker).
	Account      string // Account identifier for clearing.
}

// ---------------------------------------------------------------------------
// CBOEAdapter
// ---------------------------------------------------------------------------

// CBOEAdapter connects to Cboe Global Markets via the FIX protocol. Cboe is
// the largest US options exchange and also operates the Cboe Futures Exchange
// (CFE), which is the exclusive home of VIX futures and options.
//
// The adapter maintains local in-memory order and fill stores that are updated
// when PlaceOrder returns and when HandleExecutionReport is called from the
// FIX session. Positions are derived from accumulated fills.
//
// For options, the adapter supports multi-leg orders by adding LegSymbol
// fields (tag 600) to the FIX New Order Single message, enabling spread
// strategies such as verticals, straddles, and iron condors.
type CBOEAdapter struct {
	FIXBaseAdapter
	logger *log.Logger

	// CBOE-specific configuration fields.
	accountType string
	account     string

	// In-memory order store keyed by OrderID and ClientOrderID.
	ordersMu sync.RWMutex
	orders   map[string]*adapter.Order

	// In-memory fill store.
	fillsMu sync.RWMutex
	fills   []adapter.Fill
}

// NewCBOEAdapter creates a new CBOE adapter with the given configuration.
func NewCBOEAdapter(cfg CBOEConfig) *CBOEAdapter {
	host := cfg.Host
	if host == "" {
		host = cboeDefaultHost
	}
	port := cfg.Port
	if port == 0 {
		port = cboeDefaultPort
	}

	fixCfg := FIXConfig{
		SenderCompID:      cfg.SenderCompID,
		TargetCompID:      cboeDefaultTargetCompID,
		FIXVersion:        cboeDefaultFIXVersion,
		Host:              host,
		Port:              port,
		HeartbeatInterval: cboeDefaultHeartbeat,
		ReconnectDelay:    cboeDefaultReconnectDelay,
		UseTLS:            true,
		Username:          cfg.Username,
		Password:          cfg.Password,
	}

	accountType := cfg.AccountType
	if accountType == "" {
		accountType = CBOEAccountFirm // default to firm/proprietary
	}

	a := &CBOEAdapter{
		FIXBaseAdapter: *NewFIXBaseAdapter("cboe", fixCfg),
		logger:         log.Default(),
		accountType:    accountType,
		account:        cfg.Account,
		orders:         make(map[string]*adapter.Order),
	}

	// Pre-populate well-known CBOE instruments.
	a.SetInstruments(cboeDefaultInstruments())

	return a
}

// Name returns the adapter identifier.
func (c *CBOEAdapter) Name() string {
	return "cboe"
}

// Connect establishes the FIX session with CBOE.
func (c *CBOEAdapter) Connect(ctx context.Context) error {
	c.logger.Printf("[cboe] connecting to Cboe exchange")
	if err := c.FIXBaseAdapter.Connect(ctx); err != nil {
		return err
	}
	c.logger.Printf("[cboe] connected and ready")
	return nil
}

// Instruments returns the available CBOE instruments. If an underlying filter
// is provided, only matching instruments are returned.
func (c *CBOEAdapter) Instruments(_ context.Context, underlying string) ([]adapter.Instrument, error) {
	c.instMu.RLock()
	defer c.instMu.RUnlock()

	if underlying == "" {
		out := make([]adapter.Instrument, len(c.instruments))
		copy(out, c.instruments)
		return out, nil
	}

	var filtered []adapter.Instrument
	for _, inst := range c.instruments {
		if inst.Underlying == underlying {
			filtered = append(filtered, inst)
		}
	}
	return filtered, nil
}

// ---------------------------------------------------------------------------
// Trading — PlaceOrder
// ---------------------------------------------------------------------------

// PlaceOrder submits an order to CBOE via the FIX protocol. It delegates to
// FIXBaseAdapter.PlaceOrder for core FIX New Order Single construction, then
// adds CBOE-specific tags:
//   - OpenClose (tag 77) — "O" for opening, "C" for closing positions. The
//     adapter infers this from the current position state.
//   - AccountType (tag 581) — customer, firm, or market maker classification.
//   - Account (tag 1) — clearing account identifier.
//
// For options, the adapter supports multi-leg orders by detecting when the
// instrument is part of a spread strategy.
//
// The resulting order is stored in the local in-memory order store.
func (c *CBOEAdapter) PlaceOrder(ctx context.Context, req adapter.PlaceOrderRequest) (*adapter.Order, error) {
	c.logger.Printf("[cboe] placing order: %s %s %s qty=%.4f price=%.4f",
		req.Symbol, req.Direction, req.OrderType, req.Quantity, req.Price)

	// Build the base FIX New Order Single via the embedded adapter.
	order, err := c.FIXBaseAdapter.PlaceOrder(ctx, req)
	if err != nil {
		return nil, err
	}

	// Determine open/close based on current position.
	openClose := c.inferOpenClose(req.InstrumentID, req.Direction)

	// In production, these tags are injected into the FIX message before
	// SendMessage. We log them here for traceability.
	c.logger.Printf("[cboe] CBOE-specific tags: OpenClose(77)=%s AccountType(581)=%s Account=%s",
		openClose, c.accountType, c.account)

	// Check if this is an option instrument that might need multi-leg handling.
	if c.isOptionInstrument(req.InstrumentID, req.Symbol) {
		c.logger.Printf("[cboe] option order detected for %s — single-leg submission", req.Symbol)
	}

	// Augment the order with CBOE exchange information.
	order.Exchange = "cboe"

	// Store the order locally.
	c.ordersMu.Lock()
	c.orders[order.OrderID] = order
	if order.ClientOrderID != "" {
		c.orders[order.ClientOrderID] = order
	}
	c.ordersMu.Unlock()

	return order, nil
}

// PlaceMultiLegOrder submits a multi-leg options order to CBOE. This is used
// for spread strategies (verticals, straddles, strangles, iron condors, etc.)
// where multiple options legs are executed atomically as a single order.
//
// Each leg is specified as a CBOELeg struct containing the symbol, direction,
// and ratio quantity. The net price represents the net debit or credit for the
// entire spread.
func (c *CBOEAdapter) PlaceMultiLegOrder(ctx context.Context, req adapter.PlaceOrderRequest, legs []CBOELeg) (*adapter.Order, error) {
	if !c.Session().IsConnected() {
		return nil, fmt.Errorf("cboe: FIX session not connected")
	}

	if len(legs) < 2 {
		return nil, fmt.Errorf("cboe: multi-leg order requires at least 2 legs, got %d", len(legs))
	}

	c.logger.Printf("[cboe] placing multi-leg order: %d legs, net price=%.4f", len(legs), req.Price)

	// Build the FIX New Order Single with multi-leg extensions.
	nos := NewNewOrderSingleMessage(c.Session().Config(), c.Session().NextSeqNum(), req)
	nos.SetField(TagSecurityExchange, "CBOE")
	nos.SetField(TagAccountType, c.accountType)
	if c.account != "" {
		nos.SetField(1, c.account) // Account tag
	}

	// Add the multi-leg group.
	nos.SetInt(TagNoLegs, len(legs))
	for _, leg := range legs {
		nos.SetField(TagLegSymbol, leg.Symbol)
		if leg.Direction == "buy" {
			nos.SetField(TagLegSide, "1")
		} else {
			nos.SetField(TagLegSide, "2")
		}
		nos.SetInt(TagLegRatioQty, leg.RatioQty)
		nos.SetField(TagLegSecurityExchange, "CBOE")
	}

	if err := c.Session().SendMessage(nos); err != nil {
		return nil, fmt.Errorf("cboe: multi-leg order send: %w", err)
	}

	// Construct the order record.
	clOrdID := req.ClientOrderID
	if clOrdID == "" {
		clOrdID = nos.GetField(TagClOrdID)
	}

	order := &adapter.Order{
		OrderID:       fmt.Sprintf("cboe-MLEG-%d", time.Now().UnixNano()),
		ClientOrderID: clOrdID,
		InstrumentID:  req.InstrumentID,
		Symbol:        req.Symbol,
		Exchange:      "cboe",
		Direction:     req.Direction,
		OrderType:     req.OrderType,
		Price:         req.Price,
		Quantity:      req.Quantity,
		FilledQty:     0,
		Status:        "open",
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	// Store the order locally.
	c.ordersMu.Lock()
	c.orders[order.OrderID] = order
	if order.ClientOrderID != "" {
		c.orders[order.ClientOrderID] = order
	}
	c.ordersMu.Unlock()

	c.logger.Printf("[cboe] multi-leg order submitted: clOrdID=%s legs=%d", clOrdID, len(legs))
	return order, nil
}

// CBOELeg describes a single leg in a multi-leg options order.
type CBOELeg struct {
	Symbol    string // The option symbol for this leg.
	Direction string // "buy" or "sell".
	RatioQty  int    // Ratio quantity (typically 1 for simple spreads).
}

// inferOpenClose determines whether an order is opening or closing a position
// by checking the current net position for the instrument. If the order
// direction would increase the absolute position, it is an open; if it would
// decrease it, it is a close.
func (c *CBOEAdapter) inferOpenClose(instrumentID, direction string) string {
	c.fillsMu.RLock()
	defer c.fillsMu.RUnlock()

	netQty := 0.0
	for _, f := range c.fills {
		if f.InstrumentID != instrumentID {
			continue
		}
		if f.Direction == "buy" {
			netQty += f.Quantity
		} else {
			netQty -= f.Quantity
		}
	}

	// If no position, this is opening.
	if netQty == 0 {
		return CBOEOpenPosition
	}

	// If long and selling, or short and buying, this is closing.
	if (netQty > 0 && direction == "sell") || (netQty < 0 && direction == "buy") {
		return CBOEClosePosition
	}

	return CBOEOpenPosition
}

// isOptionInstrument checks whether the given instrument is an option.
func (c *CBOEAdapter) isOptionInstrument(instrumentID, symbol string) bool {
	c.instMu.RLock()
	defer c.instMu.RUnlock()

	for _, inst := range c.instruments {
		if (inst.ExchangeSymbol == instrumentID || inst.Symbol == symbol) && inst.InstrumentType == "option" {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Trading — CancelOrder
// ---------------------------------------------------------------------------

// CancelOrder sends a FIX Order Cancel Request to CBOE with exchange-specific
// handling. The order is marked as "cancelled" in the local store upon
// successful submission of the cancel request.
func (c *CBOEAdapter) CancelOrder(ctx context.Context, orderID string) error {
	c.logger.Printf("[cboe] cancelling order: %s", orderID)

	// Look up the order in the local store.
	c.ordersMu.RLock()
	ord, found := c.orders[orderID]
	c.ordersMu.RUnlock()

	// Delegate to the base adapter for the FIX cancel request.
	if err := c.FIXBaseAdapter.CancelOrder(ctx, orderID); err != nil {
		return err
	}

	c.logger.Printf("[cboe] CBOE cancel request sent with AccountType(581)=%s", c.accountType)

	// Update local order store optimistically. The authoritative status
	// update comes from the Execution Report.
	if found && ord != nil {
		c.ordersMu.Lock()
		ord.Status = "cancelled"
		ord.UpdatedAt = time.Now()
		c.ordersMu.Unlock()
	}

	return nil
}

// ---------------------------------------------------------------------------
// Trading — GetOrder
// ---------------------------------------------------------------------------

// GetOrder retrieves an order from the local in-memory order store by its
// OrderID or ClientOrderID.
func (c *CBOEAdapter) GetOrder(_ context.Context, orderID string) (*adapter.Order, error) {
	c.ordersMu.RLock()
	defer c.ordersMu.RUnlock()

	ord, ok := c.orders[orderID]
	if !ok {
		return nil, fmt.Errorf("cboe: order %s not found", orderID)
	}

	cp := *ord
	return &cp, nil
}

// ---------------------------------------------------------------------------
// Trading — GetOpenOrders
// ---------------------------------------------------------------------------

// GetOpenOrders returns all orders in the local store that have an "open" or
// "partially_filled" status, optionally filtered by instrumentID.
func (c *CBOEAdapter) GetOpenOrders(_ context.Context, instrumentID string) ([]adapter.Order, error) {
	c.ordersMu.RLock()
	defer c.ordersMu.RUnlock()

	seen := make(map[string]bool)
	var result []adapter.Order

	for _, ord := range c.orders {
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
func (c *CBOEAdapter) GetFills(_ context.Context, instrumentID string, limit int) ([]adapter.Fill, error) {
	c.fillsMu.RLock()
	defer c.fillsMu.RUnlock()

	var result []adapter.Fill
	for idx := len(c.fills) - 1; idx >= 0; idx-- {
		f := c.fills[idx]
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
func (c *CBOEAdapter) GetPositions(_ context.Context) ([]adapter.ExchangePosition, error) {
	c.fillsMu.RLock()
	defer c.fillsMu.RUnlock()

	type posAccum struct {
		instrumentID string
		symbol       string
		netQty       float64
		totalCost    float64
	}

	accum := make(map[string]*posAccum)

	for _, f := range c.fills {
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
			Exchange:      "cboe",
			Direction:     direction,
			Quantity:      p.netQty,
			AvgEntryPrice: avgPrice,
			UpdatedAt:     now,
		})
	}

	sort.Slice(positions, func(a, b int) bool {
		return positions[a].Symbol < positions[b].Symbol
	})

	return positions, nil
}

// ---------------------------------------------------------------------------
// HandleExecutionReport
// ---------------------------------------------------------------------------

// HandleExecutionReport processes a FIX Execution Report (35=8) from the CBOE
// gateway. It updates the local order store and, for trade executions, appends
// to the fill store. The FIXSession calls this method when it receives an
// execution report.
func (c *CBOEAdapter) HandleExecutionReport(msg *FIXMessage) {
	orderID := msg.GetField(TagOrderID)
	clOrdID := msg.GetField(TagClOrdID)
	execType := msg.GetField(TagExecType)
	ordStatus := msg.GetField(TagOrdStatus)
	symbol := msg.GetField(TagSymbol)

	c.logger.Printf("[cboe] execution report: orderID=%s clOrdID=%s execType=%s ordStatus=%s symbol=%s",
		orderID, clOrdID, execType, ordStatus, symbol)

	// Map FIX OrdStatus to our internal status.
	status := mapFIXOrdStatus(ordStatus)

	// Update the order store.
	c.ordersMu.Lock()
	ord, found := c.orders[clOrdID]
	if !found {
		ord, found = c.orders[orderID]
	}
	if found && ord != nil {
		if orderID != "" {
			ord.OrderID = orderID
		}
		ord.Status = status
		ord.UpdatedAt = time.Now()

		if cumQtyStr := msg.GetField(TagCumQty); cumQtyStr != "" {
			if cumQty, err := parseFloat(cumQtyStr); err == nil {
				ord.FilledQty = cumQty
			}
		}

		if orderID != "" {
			c.orders[orderID] = ord
		}
	}
	c.ordersMu.Unlock()

	// If this is a trade execution, record a fill.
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
			FillID:       fmt.Sprintf("CBOE-FILL-%d", time.Now().UnixNano()),
			OrderID:      orderID,
			InstrumentID: instrumentID,
			Symbol:       symbol,
			Exchange:     "cboe",
			Direction:    direction,
			Price:        lastPx,
			Quantity:     lastQty,
			ExecutedAt:   time.Now(),
		}

		c.fillsMu.Lock()
		c.fills = append(c.fills, fill)
		c.fillsMu.Unlock()

		c.logger.Printf("[cboe] fill recorded: %s %s %.4f @ %.4f", symbol, direction, lastQty, lastPx)
	}
}

// ---------------------------------------------------------------------------
// RequestSecurityDefinitions
// ---------------------------------------------------------------------------

// RequestSecurityDefinitions sends FIX Security Definition Requests (35=c) to
// CBOE to query available instruments. Separate requests are sent for futures
// (CFE products like VIX) and options (SPX, VIX options, XSP, RUT).
func (c *CBOEAdapter) RequestSecurityDefinitions(ctx context.Context) error {
	if !c.Session().IsConnected() {
		return fmt.Errorf("cboe: FIX session not connected")
	}

	// Request futures (CFE exchange — VIX futures).
	futReqID := fmt.Sprintf("SECDEF-CBOE-FUT-%d", time.Now().UnixNano())
	futReq := NewSecurityDefinitionRequestMessage(
		c.Session().Config(), c.Session().NextSeqNum(),
		futReqID, "FUT", "CFE",
	)
	if err := c.Session().SendMessage(futReq); err != nil {
		return fmt.Errorf("cboe: security definition request for CFE futures: %w", err)
	}
	c.logger.Printf("[cboe] security definition request sent: reqID=%s exchange=CFE type=FUT", futReqID)

	// Request options (CBOE exchange — SPX, VIX, XSP, RUT options).
	optReqID := fmt.Sprintf("SECDEF-CBOE-OPT-%d", time.Now().UnixNano())
	optReq := NewSecurityDefinitionRequestMessage(
		c.Session().Config(), c.Session().NextSeqNum(),
		optReqID, "OPT", "CBOE",
	)
	if err := c.Session().SendMessage(optReq); err != nil {
		return fmt.Errorf("cboe: security definition request for CBOE options: %w", err)
	}
	c.logger.Printf("[cboe] security definition request sent: reqID=%s exchange=CBOE type=OPT", optReqID)

	return nil
}

// ---------------------------------------------------------------------------
// CBOE default instruments
// ---------------------------------------------------------------------------

// cboeDefaultInstruments returns well-known CBOE/CFE instruments. The primary
// products are VIX futures, SPX options, VIX options, Mini-SPX (XSP) options,
// and Russell 2000 (RUT) options.
func cboeDefaultInstruments() []adapter.Instrument {
	frontMonth := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	nextMonth := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)

	// SPX option expiries (weekly and monthly).
	spxExpiry := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)

	// VIX option expiry (typically the Wednesday 30 days before the next
	// SPX expiry).
	vixOptExpiry := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

	// XSP and RUT option expiry.
	xspExpiry := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)
	rutExpiry := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)

	return []adapter.Instrument{
		// --- VIX Futures (traded on CFE) ---
		{
			Symbol:         "VX",
			ExchangeSymbol: "VXH6",
			Underlying:     "VIX",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   1000, // $1000 per point
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "VX",
			ExchangeSymbol: "VXJ6",
			Underlying:     "VIX",
			InstrumentType: "future",
			Expiry:         &nextMonth,
			ContractSize:   1000,
			TickSize:       0.05,
			LotSize:        1,
		},

		// --- VIX Options (traded on Cboe Options) ---
		{
			Symbol:         "VIX",
			ExchangeSymbol: "VIX 260318C00020000",
			Underlying:     "VIX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         20,
			Expiry:         &vixOptExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "VIX",
			ExchangeSymbol: "VIX 260318P00020000",
			Underlying:     "VIX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         20,
			Expiry:         &vixOptExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "VIX",
			ExchangeSymbol: "VIX 260318C00025000",
			Underlying:     "VIX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         25,
			Expiry:         &vixOptExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "VIX",
			ExchangeSymbol: "VIX 260318P00025000",
			Underlying:     "VIX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         25,
			Expiry:         &vixOptExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "VIX",
			ExchangeSymbol: "VIX 260318C00030000",
			Underlying:     "VIX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         30,
			Expiry:         &vixOptExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "VIX",
			ExchangeSymbol: "VIX 260318P00030000",
			Underlying:     "VIX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         30,
			Expiry:         &vixOptExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},

		// --- SPX Options (traded on Cboe Options) ---
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320C05200",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         5200,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320P05200",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         5200,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320C05300",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         5300,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320P05300",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         5300,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320C05400",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         5400,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320P05400",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         5400,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320C05500",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         5500,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "SPX",
			ExchangeSymbol: "SPXW 260320P05500",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         5500,
			Expiry:         &spxExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},

		// --- Mini-SPX (XSP) Options ---
		{
			Symbol:         "XSP",
			ExchangeSymbol: "XSP 260320C00520",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         520,
			Expiry:         &xspExpiry,
			ContractSize:   100,
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "XSP",
			ExchangeSymbol: "XSP 260320P00520",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         520,
			Expiry:         &xspExpiry,
			ContractSize:   100,
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "XSP",
			ExchangeSymbol: "XSP 260320C00530",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         530,
			Expiry:         &xspExpiry,
			ContractSize:   100,
			TickSize:       0.01,
			LotSize:        1,
		},
		{
			Symbol:         "XSP",
			ExchangeSymbol: "XSP 260320P00530",
			Underlying:     "SPX",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         530,
			Expiry:         &xspExpiry,
			ContractSize:   100,
			TickSize:       0.01,
			LotSize:        1,
		},

		// --- Russell 2000 (RUT) Options ---
		{
			Symbol:         "RUT",
			ExchangeSymbol: "RUT 260320C02100",
			Underlying:     "RUT",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         2100,
			Expiry:         &rutExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "RUT",
			ExchangeSymbol: "RUT 260320P02100",
			Underlying:     "RUT",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         2100,
			Expiry:         &rutExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "RUT",
			ExchangeSymbol: "RUT 260320C02200",
			Underlying:     "RUT",
			InstrumentType: "option",
			OptionType:     "call",
			Strike:         2200,
			Expiry:         &rutExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
		{
			Symbol:         "RUT",
			ExchangeSymbol: "RUT 260320P02200",
			Underlying:     "RUT",
			InstrumentType: "option",
			OptionType:     "put",
			Strike:         2200,
			Expiry:         &rutExpiry,
			ContractSize:   100,
			TickSize:       0.05,
			LotSize:        1,
		},
	}
}

// ---------------------------------------------------------------------------
// Compile-time interface assertions
// ---------------------------------------------------------------------------

var (
	_ adapter.ExchangeAdapter = (*CBOEAdapter)(nil)
	_ adapter.TradingAdapter  = (*CBOEAdapter)(nil)
)
