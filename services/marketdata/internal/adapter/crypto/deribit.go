package crypto

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// JSON-RPC helpers
// ---------------------------------------------------------------------------

type jsonRPCRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int64       `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
	Params  *subParams      `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type subParams struct {
	Channel string          `json:"channel"`
	Data    json.RawMessage `json:"data"`
}

// deribitTicker maps the relevant fields from the Deribit ticker subscription.
type deribitTicker struct {
	InstrumentName string  `json:"instrument_name"`
	Timestamp      int64   `json:"timestamp"`
	BestBidPrice   float64 `json:"best_bid_price"`
	BestAskPrice   float64 `json:"best_ask_price"`
	BestBidAmount  float64 `json:"best_bid_amount"`
	BestAskAmount  float64 `json:"best_ask_amount"`
	LastPrice      float64 `json:"last_price"`
	MarkPrice      float64 `json:"mark_price"`
	IndexPrice     float64 `json:"index_price"`
	Volume24h      float64 `json:"stats"`       // will be overridden
	OpenInterest   float64 `json:"open_interest"`
	Greeks         *struct {
		Vega  float64 `json:"vega"`
		IV    float64 `json:"iv"`
		Delta float64 `json:"delta"`
		Gamma float64 `json:"gamma"`
	} `json:"greeks,omitempty"`
}

// We need a separate struct because stats is a nested object.
type deribitTickerRaw struct {
	InstrumentName string  `json:"instrument_name"`
	Timestamp      int64   `json:"timestamp"`
	BestBidPrice   float64 `json:"best_bid_price"`
	BestAskPrice   float64 `json:"best_ask_price"`
	BestBidAmount  float64 `json:"best_bid_amount"`
	BestAskAmount  float64 `json:"best_ask_amount"`
	LastPrice      float64 `json:"last_price"`
	MarkPrice      float64 `json:"mark_price"`
	IndexPrice     float64 `json:"index_price"`
	OpenInterest   float64 `json:"open_interest"`
	Stats          *struct {
		Volume      float64 `json:"volume"`
		VolumeUSD   float64 `json:"volume_usd"`
		PriceChange float64 `json:"price_change"`
		Low         float64 `json:"low"`
		High        float64 `json:"high"`
	} `json:"stats,omitempty"`
	Greeks *struct {
		Vega  float64 `json:"vega"`
		IV    float64 `json:"iv"`
		Delta float64 `json:"delta"`
		Gamma float64 `json:"gamma"`
	} `json:"greeks,omitempty"`
}

// deribitInstrument is the shape returned by public/get_instruments.
type deribitInstrument struct {
	InstrumentName    string  `json:"instrument_name"`
	BaseCurrency      string  `json:"base_currency"`
	Kind              string  `json:"kind"`     // "future", "option", "spot"
	OptionType        string  `json:"option_type"` // "call", "put" or ""
	Strike            float64 `json:"strike"`
	ExpirationTS      int64   `json:"expiration_timestamp"`
	ContractSize      float64 `json:"contract_size"`
	TickSize          float64 `json:"tick_size"`
	MinTradeAmount    float64 `json:"min_trade_amount"`
	IsActive          bool    `json:"is_active"`
	SettlementPeriod  string  `json:"settlement_period"`
}

// ---------------------------------------------------------------------------
// DeribitAdapter
// ---------------------------------------------------------------------------

// DeribitAdapter connects to Deribit via WebSocket and streams market data.
type DeribitAdapter struct {
	wsURL     string
	apiKey    string
	apiSecret string

	conn      *websocket.Conn
	connMu    sync.Mutex
	nextID    atomic.Int64
	out       chan<- adapter.MarketTick
	subs      map[string]bool
	subsMu    sync.Mutex

	doneCh    chan struct{}
	cancelFn  context.CancelFunc

	// pending stores channels waiting for RPC responses keyed by request id.
	pending   map[int64]chan json.RawMessage
	pendingMu sync.Mutex
}

// NewDeribitAdapter creates a new adapter targeting the given WebSocket URL.
// Pass apiKey and apiSecret as empty strings for public-only access.
func NewDeribitAdapter(wsURL, apiKey, apiSecret string) *DeribitAdapter {
	return &DeribitAdapter{
		wsURL:     wsURL,
		apiKey:    apiKey,
		apiSecret: apiSecret,
		subs:      make(map[string]bool),
		pending:   make(map[int64]chan json.RawMessage),
	}
}

func (d *DeribitAdapter) Name() string { return "deribit" }

// Connect dials the Deribit WebSocket and starts the read loop.
func (d *DeribitAdapter) Connect(ctx context.Context) error {
	d.connMu.Lock()
	defer d.connMu.Unlock()

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, d.wsURL, http.Header{})
	if err != nil {
		return fmt.Errorf("deribit dial: %w", err)
	}
	d.conn = conn
	d.doneCh = make(chan struct{})

	innerCtx, cancel := context.WithCancel(context.Background())
	d.cancelFn = cancel

	go d.readLoop(innerCtx)

	// Authenticate if credentials are provided.
	if d.apiKey != "" && d.apiSecret != "" {
		if err := d.authenticate(ctx); err != nil {
			return fmt.Errorf("deribit auth: %w", err)
		}
	}

	log.Printf("[deribit] connected to %s", d.wsURL)
	return nil
}

// Disconnect closes the WebSocket connection.
func (d *DeribitAdapter) Disconnect(_ context.Context) error {
	if d.cancelFn != nil {
		d.cancelFn()
	}
	d.connMu.Lock()
	defer d.connMu.Unlock()
	if d.conn != nil {
		err := d.conn.WriteMessage(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		)
		if err != nil {
			log.Printf("[deribit] close write error: %v", err)
		}
		return d.conn.Close()
	}
	return nil
}

// Instruments fetches all active instruments for the given underlying (e.g. "BTC").
func (d *DeribitAdapter) Instruments(ctx context.Context, underlying string) ([]adapter.Instrument, error) {
	// We try both futures/perpetuals and options.
	var all []adapter.Instrument
	for _, kind := range []string{"future", "option"} {
		params := map[string]interface{}{
			"currency": strings.ToUpper(underlying),
			"kind":     kind,
			"expired":  false,
		}
		raw, err := d.call(ctx, "public/get_instruments", params)
		if err != nil {
			return nil, fmt.Errorf("get_instruments (%s): %w", kind, err)
		}

		var instruments []deribitInstrument
		if err := json.Unmarshal(raw, &instruments); err != nil {
			return nil, fmt.Errorf("unmarshal instruments: %w", err)
		}
		for _, inst := range instruments {
			if !inst.IsActive {
				continue
			}
			a := adapter.Instrument{
				Symbol:         inst.InstrumentName,
				ExchangeSymbol: inst.InstrumentName,
				Underlying:     inst.BaseCurrency,
				InstrumentType: inst.Kind,
				OptionType:     inst.OptionType,
				Strike:         inst.Strike,
				ContractSize:   inst.ContractSize,
				TickSize:       inst.TickSize,
				LotSize:        inst.MinTradeAmount,
			}
			if inst.ExpirationTS > 0 {
				t := time.UnixMilli(inst.ExpirationTS)
				a.Expiry = &t
			}
			// Deribit uses "future" for perpetuals too; perpetual has settlement_period "perpetual".
			if inst.Kind == "future" && inst.SettlementPeriod == "perpetual" {
				a.InstrumentType = "perpetual"
			}
			all = append(all, a)
		}
	}
	return all, nil
}

// SubscribeMarketData subscribes to ticker updates for the given symbols.
func (d *DeribitAdapter) SubscribeMarketData(ctx context.Context, symbols []string, out chan<- adapter.MarketTick) error {
	d.out = out

	channels := make([]string, 0, len(symbols))
	d.subsMu.Lock()
	for _, s := range symbols {
		ch := "ticker." + s + ".100ms"
		channels = append(channels, ch)
		d.subs[ch] = true
	}
	d.subsMu.Unlock()

	params := map[string]interface{}{
		"channels": channels,
	}
	_, err := d.call(ctx, "public/subscribe", params)
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	log.Printf("[deribit] subscribed to %d channels", len(channels))
	return nil
}

// UnsubscribeMarketData removes subscriptions for the given symbols.
func (d *DeribitAdapter) UnsubscribeMarketData(ctx context.Context, symbols []string) error {
	channels := make([]string, 0, len(symbols))
	d.subsMu.Lock()
	for _, s := range symbols {
		ch := "ticker." + s + ".100ms"
		channels = append(channels, ch)
		delete(d.subs, ch)
	}
	d.subsMu.Unlock()

	params := map[string]interface{}{
		"channels": channels,
	}
	_, err := d.call(ctx, "public/unsubscribe", params)
	return err
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (d *DeribitAdapter) authenticate(ctx context.Context) error {
	params := map[string]interface{}{
		"grant_type":    "client_credentials",
		"client_id":     d.apiKey,
		"client_secret": d.apiSecret,
	}
	_, err := d.call(ctx, "public/auth", params)
	return err
}

// call sends a JSON-RPC request and blocks until a response arrives.
func (d *DeribitAdapter) call(ctx context.Context, method string, params interface{}) (json.RawMessage, error) {
	id := d.nextID.Add(1)
	req := jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}

	respCh := make(chan json.RawMessage, 1)
	d.pendingMu.Lock()
	d.pending[id] = respCh
	d.pendingMu.Unlock()

	defer func() {
		d.pendingMu.Lock()
		delete(d.pending, id)
		d.pendingMu.Unlock()
	}()

	d.connMu.Lock()
	err := d.conn.WriteJSON(req)
	d.connMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("write rpc: %w", err)
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case raw := <-respCh:
		return raw, nil
	case <-time.After(15 * time.Second):
		return nil, fmt.Errorf("rpc timeout for %s (id=%d)", method, id)
	}
}

// readLoop continuously reads messages from the WebSocket connection.
func (d *DeribitAdapter) readLoop(ctx context.Context) {
	defer close(d.doneCh)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		_, msg, err := d.conn.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("[deribit] connection closed normally")
				return
			}
			log.Printf("[deribit] read error: %v -- attempting reconnect", err)
			d.reconnect(ctx)
			return
		}

		var resp jsonRPCResponse
		if err := json.Unmarshal(msg, &resp); err != nil {
			log.Printf("[deribit] unmarshal error: %v", err)
			continue
		}

		// If this is a response to a pending RPC call, dispatch it.
		if resp.ID != nil {
			d.pendingMu.Lock()
			ch, ok := d.pending[*resp.ID]
			d.pendingMu.Unlock()
			if ok {
				if resp.Error != nil {
					log.Printf("[deribit] rpc error id=%d: %s", *resp.ID, resp.Error.Message)
					// Send nil to unblock caller.
					ch <- nil
				} else {
					ch <- resp.Result
				}
			}
			continue
		}

		// Subscription notification (method == "subscription").
		if resp.Method == "subscription" && resp.Params != nil {
			d.handleSubscription(resp.Params)
		}
	}
}

func (d *DeribitAdapter) handleSubscription(params *subParams) {
	if d.out == nil {
		return
	}

	var raw deribitTickerRaw
	if err := json.Unmarshal(params.Data, &raw); err != nil {
		log.Printf("[deribit] ticker unmarshal: %v", err)
		return
	}

	tick := adapter.MarketTick{
		InstrumentID: raw.InstrumentName,
		Symbol:       raw.InstrumentName,
		Exchange:     "deribit",
		Timestamp:    time.UnixMilli(raw.Timestamp),
		BidPrice:     ptrF64(raw.BestBidPrice),
		AskPrice:     ptrF64(raw.BestAskPrice),
		LastPrice:    ptrF64(raw.LastPrice),
		MarkPrice:    ptrF64(raw.MarkPrice),
		IndexPrice:   ptrF64(raw.IndexPrice),
		BidSize:      ptrF64(raw.BestBidAmount),
		AskSize:      ptrF64(raw.BestAskAmount),
		OpenInterest: ptrF64(raw.OpenInterest),
	}

	if raw.Stats != nil {
		tick.Volume24h = ptrF64(raw.Stats.Volume)
	}
	if raw.Greeks != nil {
		tick.ImpliedVol = ptrF64(raw.Greeks.IV)
	}

	// Non-blocking send so a slow consumer does not stall the read loop.
	select {
	case d.out <- tick:
	default:
		log.Printf("[deribit] tick channel full, dropping %s", raw.InstrumentName)
	}
}

func (d *DeribitAdapter) reconnect(ctx context.Context) {
	log.Printf("[deribit] starting reconnect loop")
	for attempt := 1; ; attempt++ {
		select {
		case <-ctx.Done():
			return
		default:
		}

		wait := time.Duration(attempt) * 2 * time.Second
		if wait > 30*time.Second {
			wait = 30 * time.Second
		}
		time.Sleep(wait)

		dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
		conn, _, err := dialer.DialContext(ctx, d.wsURL, http.Header{})
		if err != nil {
			log.Printf("[deribit] reconnect attempt %d failed: %v", attempt, err)
			continue
		}

		d.connMu.Lock()
		d.conn = conn
		d.connMu.Unlock()
		d.doneCh = make(chan struct{})

		log.Printf("[deribit] reconnected on attempt %d", attempt)

		// Re-authenticate if needed.
		if d.apiKey != "" && d.apiSecret != "" {
			if err := d.authenticate(ctx); err != nil {
				log.Printf("[deribit] re-auth failed: %v", err)
			}
		}

		// Resubscribe to all channels.
		d.subsMu.Lock()
		channels := make([]string, 0, len(d.subs))
		for ch := range d.subs {
			channels = append(channels, ch)
		}
		d.subsMu.Unlock()

		if len(channels) > 0 {
			params := map[string]interface{}{"channels": channels}
			_, err := d.call(ctx, "public/subscribe", params)
			if err != nil {
				log.Printf("[deribit] resubscribe failed: %v", err)
			}
		}

		// Restart read loop.
		go d.readLoop(ctx)
		return
	}
}

func ptrF64(v float64) *float64 {
	return &v
}
