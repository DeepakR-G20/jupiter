package traditional

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// CME-specific constants
// ---------------------------------------------------------------------------

const (
	// CME Globex FIX gateway defaults. In production, these come from the
	// CME-provided configuration (FIXSTP) and vary by environment (cert,
	// new release, production).
	cmeDefaultFIXVersion      = FIXVersion44
	cmeDefaultHost            = "fix.cmegroup.com"
	cmeDefaultPort            = 443
	cmeDefaultHeartbeat       = 30 // seconds
	cmeDefaultReconnectDelay  = 5 * time.Second
	cmeDefaultTargetCompID    = "CME"
)

// CME market segment identifiers used for routing.
const (
	CMESegmentEquityIndex  = "EI" // E-mini S&P 500, Nasdaq, etc.
	CMESegmentInterestRate = "IR" // Treasury Bonds, Notes, Eurodollars.
	CMESegmentEnergy       = "EN" // Crude Oil, Natural Gas.
	CMESegmentMetals       = "MT" // Gold, Silver, Copper.
	CMESegmentFX           = "FX" // Currency futures.
	CMESegmentAgriculture  = "AG" // Corn, Soybeans, Wheat.
)

// ---------------------------------------------------------------------------
// CMEConfig
// ---------------------------------------------------------------------------

// CMEConfig holds CME-specific configuration that extends the base FIX config.
type CMEConfig struct {
	// FirmID is the CME-assigned firm identifier used in order routing.
	FirmID string
	// MarketSegment restricts which products the adapter subscribes to.
	// An empty value means all segments.
	MarketSegment string
	// SenderCompID for the CME FIX session (assigned by CME).
	SenderCompID string
	// Host overrides the default CME FIX gateway.
	Host string
	// Port overrides the default CME FIX port.
	Port int
	// Username for Logon authentication.
	Username string
	// Password for Logon authentication.
	Password string
}

// ---------------------------------------------------------------------------
// CMEAdapter
// ---------------------------------------------------------------------------

// CMEAdapter connects to CME Group (Globex) via the FIX protocol for market
// data and order execution. CME is the world's largest derivatives exchange,
// offering futures and options on equity indices, interest rates, energy,
// metals, agriculture, and FX.
//
// The adapter embeds FIXBaseAdapter for session management and message
// construction, adding CME-specific instrument definitions, Security
// Definition Request handling, and order field extensions (e.g., FirmID,
// CustomerTypeIndicator).
//
// In production, the CME FIX gateway requires:
//   - A valid SenderCompID assigned by CME during onboarding.
//   - TLS client certificate authentication (mTLS).
//   - Conformance testing through CME's certification environment.
//   - Proper iLink / Globex message extensions for order entry.
type CMEAdapter struct {
	FIXBaseAdapter
	firmID        string
	marketSegment string
	logger        *log.Logger
}

// NewCMEAdapter creates a new CME adapter with the given configuration.
func NewCMEAdapter(cfg CMEConfig) *CMEAdapter {
	host := cfg.Host
	if host == "" {
		host = cmeDefaultHost
	}
	port := cfg.Port
	if port == 0 {
		port = cmeDefaultPort
	}

	fixCfg := FIXConfig{
		SenderCompID:      cfg.SenderCompID,
		TargetCompID:      cmeDefaultTargetCompID,
		FIXVersion:        cmeDefaultFIXVersion,
		Host:              host,
		Port:              port,
		HeartbeatInterval: cmeDefaultHeartbeat,
		ReconnectDelay:    cmeDefaultReconnectDelay,
		UseTLS:            true, // CME always requires TLS.
		Username:          cfg.Username,
		Password:          cfg.Password,
	}

	a := &CMEAdapter{
		FIXBaseAdapter: *NewFIXBaseAdapter("cme", fixCfg),
		firmID:         cfg.FirmID,
		marketSegment:  cfg.MarketSegment,
		logger:         log.Default(),
	}

	// Pre-populate the well-known CME instruments.
	a.SetInstruments(cmeDefaultInstruments())

	return a
}

// Name returns the adapter identifier.
func (c *CMEAdapter) Name() string {
	return "cme"
}

// Connect establishes the FIX session with CME Globex. In production, this
// would also:
//   - Perform mTLS handshake with the CME gateway.
//   - Send a Security Definition Request to discover available instruments.
//   - Register for mass quote acknowledgements if acting as a market maker.
func (c *CMEAdapter) Connect(ctx context.Context) error {
	c.logger.Printf("[cme] connecting to CME Globex (firmID=%s segment=%s)", c.firmID, c.marketSegment)

	if err := c.FIXBaseAdapter.Connect(ctx); err != nil {
		return err
	}

	// In production, we would send a Security Definition Request to refresh
	// the instrument list from the exchange rather than relying on static
	// definitions.
	c.logger.Printf("[cme] sending Security Definition Request (simulated)")
	secDefReq := NewSecurityDefinitionRequestMessage(
		c.Session().Config(), c.Session().NextSeqNum(),
		fmt.Sprintf("SECDEF-CME-%d", time.Now().UnixNano()),
		"FUT", // SecurityType = Future
		"CME",
	)
	if err := c.Session().SendMessage(secDefReq); err != nil {
		c.logger.Printf("[cme] security definition request failed (non-fatal): %v", err)
	}

	c.logger.Printf("[cme] connected and ready")
	return nil
}

// Instruments returns the available CME instruments. If an underlying filter
// is provided, only instruments matching that underlying are returned.
func (c *CMEAdapter) Instruments(_ context.Context, underlying string) ([]adapter.Instrument, error) {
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

// SubscribeMarketData subscribes to CME market data for the given symbols.
// CME market data is delivered via the CME Market Data Platform (MDP) which
// uses FIX-style Market Data Incremental Refresh messages. The adapter first
// sends a Security Definition Request for each symbol to ensure the instrument
// is recognized, then sends a Market Data Request.
func (c *CMEAdapter) SubscribeMarketData(ctx context.Context, symbols []string, out chan<- adapter.MarketTick) error {
	c.logger.Printf("[cme] subscribing to market data: %v", symbols)

	// For CME, we may need to send per-symbol Security Definition Requests
	// before subscribing to market data, especially for options or
	// non-standard contracts.
	for _, sym := range symbols {
		c.logger.Printf("[cme] requesting security definition for %s (simulated)", sym)
		secDefReq := NewSecurityDefinitionRequestMessage(
			c.Session().Config(), c.Session().NextSeqNum(),
			fmt.Sprintf("SECDEF-%s-%d", sym, time.Now().UnixNano()),
			"", // no type filter
			"CME",
		)
		secDefReq.SetField(TagSymbol, sym)
		if err := c.Session().SendMessage(secDefReq); err != nil {
			c.logger.Printf("[cme] security definition request for %s failed (non-fatal): %v", sym, err)
		}
	}

	// Delegate to the base adapter for the Market Data Request.
	return c.FIXBaseAdapter.SubscribeMarketData(ctx, symbols, out)
}

// PlaceOrder submits an order to CME Globex. Extends the base FIX New Order
// Single with CME-specific fields:
//   - Account (tag 1) set to the firm ID.
//   - CustomerTypeIndicator (tag 9702) for CME audit trail.
//   - ManualOrderIndicator (tag 1028) = N for automated trading.
func (c *CMEAdapter) PlaceOrder(ctx context.Context, req adapter.PlaceOrderRequest) (*adapter.Order, error) {
	c.logger.Printf("[cme] placing order: %s %s %s qty=%.4f price=%.4f",
		req.Symbol, req.Direction, req.OrderType, req.Quantity, req.Price)

	// Use the base adapter to construct and send the FIX message.
	order, err := c.FIXBaseAdapter.PlaceOrder(ctx, req)
	if err != nil {
		return nil, err
	}

	// In production, we would intercept the FIX message before sending to add
	// CME-specific tags:
	//   msg.SetField(1, c.firmID)            // Account
	//   msg.SetField(9702, "1")              // CustomerTypeIndicator: 1 = member
	//   msg.SetField(1028, "N")              // ManualOrderIndicator: N = automated
	//   msg.SetField(21, "1")                // HandlInst: 1 = automated, no broker
	c.logger.Printf("[cme] CME-specific tags would be added: Account=%s ManualOrderIndicator=N", c.firmID)

	return order, nil
}

// GetOpenOrders retrieves open orders from the CME adapter's local order
// store. CME FIX does not support on-demand order queries; order state is
// maintained from Execution Reports received during the session.
func (c *CMEAdapter) GetOpenOrders(ctx context.Context, instrumentID string) ([]adapter.Order, error) {
	c.logger.Printf("[cme] GetOpenOrders for instrument %s", instrumentID)
	// In production, this would query a local order book maintained from
	// Execution Report callbacks. The CME FIX gateway does not support
	// OrderStatusRequest (35=H) for batch queries.
	return c.FIXBaseAdapter.GetOpenOrders(ctx, instrumentID)
}

// GetFills retrieves recent fills from the CME adapter's local fill store.
func (c *CMEAdapter) GetFills(ctx context.Context, instrumentID string, limit int) ([]adapter.Fill, error) {
	c.logger.Printf("[cme] GetFills for instrument %s (limit %d)", instrumentID, limit)
	// In production: query the local fill store populated from Execution
	// Reports with ExecType=Trade (150=F).
	return c.FIXBaseAdapter.GetFills(ctx, instrumentID, limit)
}

// GetPositions retrieves current positions derived from fill accumulation.
func (c *CMEAdapter) GetPositions(ctx context.Context) ([]adapter.ExchangePosition, error) {
	c.logger.Printf("[cme] GetPositions")
	// In production: positions are calculated from fills. CME also provides
	// end-of-day position reports via the CME Clearing file feeds.
	return c.FIXBaseAdapter.GetPositions(ctx)
}

// ---------------------------------------------------------------------------
// CME default instruments
// ---------------------------------------------------------------------------

// cmeDefaultInstruments returns a set of well-known CME futures contracts that
// the adapter recognises. In production, this list would be dynamically
// populated from Security Definition responses. The symbols use CME Globex
// conventions.
func cmeDefaultInstruments() []adapter.Instrument {
	// Helper to create a pointer to a future expiry. CME futures typically
	// expire on the third Friday of the contract month; we use the 15th as
	// an approximation.
	futExpiry := func(year int, month time.Month) *time.Time {
		t := time.Date(year, month, 15, 0, 0, 0, 0, time.UTC)
		return &t
	}

	// Front-month approximations (would be dynamic in production).
	frontMonth := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	_ = futExpiry // used in the definitions below

	return []adapter.Instrument{
		// --- Equity Index Futures ---
		{
			Symbol:         "ES",
			ExchangeSymbol: "ESH6",
			Underlying:     "S&P500",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   50,
			TickSize:       0.25,
			LotSize:        1,
		},
		{
			Symbol:         "NQ",
			ExchangeSymbol: "NQH6",
			Underlying:     "NASDAQ100",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   20,
			TickSize:       0.25,
			LotSize:        1,
		},

		// --- Interest Rate Futures ---
		{
			Symbol:         "ZB",
			ExchangeSymbol: "ZBH6",
			Underlying:     "TBOND",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   100000,
			TickSize:       0.03125, // 1/32nd
			LotSize:        1,
		},
		{
			Symbol:         "ZN",
			ExchangeSymbol: "ZNH6",
			Underlying:     "TNOTE10Y",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   100000,
			TickSize:       0.015625, // 1/64th
			LotSize:        1,
		},

		// --- Energy Futures ---
		{
			Symbol:         "CL",
			ExchangeSymbol: "CLH6",
			Underlying:     "CRUDEOIL",
			InstrumentType: "future",
			Expiry:         &frontMonth,
			ContractSize:   1000, // 1000 barrels
			TickSize:       0.01,
			LotSize:        1,
		},

		// --- Metals Futures ---
		{
			Symbol:         "GC",
			ExchangeSymbol: "GCJ6",
			Underlying:     "GOLD",
			InstrumentType: "future",
			Expiry:         futExpiry(2026, time.April),
			ContractSize:   100, // 100 troy ounces
			TickSize:       0.10,
			LotSize:        1,
		},
	}
}

// ---------------------------------------------------------------------------
// Compile-time interface assertions
// ---------------------------------------------------------------------------

// Verify that CMEAdapter satisfies both ExchangeAdapter and TradingAdapter.
var (
	_ adapter.ExchangeAdapter = (*CMEAdapter)(nil)
	_ adapter.TradingAdapter  = (*CMEAdapter)(nil)
)
