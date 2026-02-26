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
// Bybit message types
// ---------------------------------------------------------------------------

type bybitSubRequest struct {
	Op   string   `json:"op"`
	Args []string `json:"args"`
	ReqID string  `json:"req_id,omitempty"`
}

// bybitWSMessage is the outer envelope for push data from Bybit v5 public WS.
type bybitWSMessage struct {
	// Subscription response fields.
	Op      string `json:"op,omitempty"`
	Success bool   `json:"success,omitempty"`
	RetMsg  string `json:"ret_msg,omitempty"`
	ReqID   string `json:"req_id,omitempty"`

	// Push data fields.
	Topic string          `json:"topic,omitempty"`
	Type  string          `json:"type,omitempty"` // "snapshot" or "delta"
	Ts    int64           `json:"ts,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// bybitTicker maps the relevant fields from Bybit's tickers topic.
type bybitTicker struct {
	Symbol      string `json:"symbol"`
	LastPrice   string `json:"lastPrice"`
	Bid1Price   string `json:"bid1Price"`
	Ask1Price   string `json:"ask1Price"`
	Bid1Size    string `json:"bid1Size"`
	Ask1Size    string `json:"ask1Size"`
	Volume24h   string `json:"volume24h"`
	Turnover24h string `json:"turnover24h"`
	HighPrice24h string `json:"highPrice24h"`
	LowPrice24h  string `json:"lowPrice24h"`
	MarkPrice    string `json:"markPrice"`
	IndexPrice   string `json:"indexPrice"`
	OpenInterest string `json:"openInterest"`
}

// ---------------------------------------------------------------------------
// BybitAdapter
// ---------------------------------------------------------------------------

// BybitAdapter streams market data from the Bybit v5 public WebSocket API.
// Bybit uses separate WebSocket endpoints per category:
//   - wss://stream.bybit.com/v5/public/spot
//   - wss://stream.bybit.com/v5/public/linear (USDT perpetuals & futures)
//
// The adapter connects to the configured URL and multiplexes subscriptions
// through a single connection. For multi-category support, instantiate
// multiple adapters with different URLs.
type BybitAdapter struct {
	wsURL string

	conn     *websocket.Conn
	connMu   sync.Mutex
	nextID   atomic.Int64
	out      chan<- adapter.MarketTick
	subs     map[string]bool // keyed by topic, e.g. "tickers.BTCUSDT"
	subsMu   sync.Mutex

	doneCh   chan struct{}
	cancelFn context.CancelFunc
}

// NewBybitAdapter creates a new Bybit adapter with the given WebSocket URL.
// Example URLs:
//
//	wss://stream.bybit.com/v5/public/spot
//	wss://stream.bybit.com/v5/public/linear
func NewBybitAdapter(wsURL string) *BybitAdapter {
	return &BybitAdapter{
		wsURL: wsURL,
		subs:  make(map[string]bool),
	}
}

func (b *BybitAdapter) Name() string { return "bybit" }

// Connect establishes the WebSocket connection and starts the read loop.
func (b *BybitAdapter) Connect(ctx context.Context) error {
	b.connMu.Lock()
	defer b.connMu.Unlock()

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, b.wsURL, http.Header{})
	if err != nil {
		return fmt.Errorf("bybit dial: %w", err)
	}
	b.conn = conn
	b.doneCh = make(chan struct{})

	innerCtx, cancel := context.WithCancel(context.Background())
	b.cancelFn = cancel

	go b.readLoop(innerCtx)

	log.Printf("[bybit] connected to %s", b.wsURL)
	return nil
}

// Disconnect closes the WebSocket connection.
func (b *BybitAdapter) Disconnect(_ context.Context) error {
	if b.cancelFn != nil {
		b.cancelFn()
	}
	b.connMu.Lock()
	defer b.connMu.Unlock()
	if b.conn != nil {
		err := b.conn.WriteMessage(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		)
		if err != nil {
			log.Printf("[bybit] close write error: %v", err)
		}
		return b.conn.Close()
	}
	return nil
}

// Instruments returns a static list of commonly-traded instruments.
// For a production system this would call Bybit's REST API
// (GET /v5/market/instruments-info).
func (b *BybitAdapter) Instruments(_ context.Context, underlying string) ([]adapter.Instrument, error) {
	ul := strings.ToUpper(underlying)
	pairs := map[string][]adapter.Instrument{
		"BTC": {
			{Symbol: "BTCUSDT", ExchangeSymbol: "BTCUSDT", Underlying: "BTC", InstrumentType: "spot", ContractSize: 1, TickSize: 0.01, LotSize: 0.000001},
			{Symbol: "BTCUSDT-PERP", ExchangeSymbol: "BTCUSDT", Underlying: "BTC", InstrumentType: "perpetual", ContractSize: 0.001, TickSize: 0.1, LotSize: 0.001},
			{Symbol: "BTCUSD-PERP", ExchangeSymbol: "BTCUSD", Underlying: "BTC", InstrumentType: "perpetual", ContractSize: 1, TickSize: 0.5, LotSize: 1},
		},
		"ETH": {
			{Symbol: "ETHUSDT", ExchangeSymbol: "ETHUSDT", Underlying: "ETH", InstrumentType: "spot", ContractSize: 1, TickSize: 0.01, LotSize: 0.00001},
			{Symbol: "ETHUSDT-PERP", ExchangeSymbol: "ETHUSDT", Underlying: "ETH", InstrumentType: "perpetual", ContractSize: 0.01, TickSize: 0.01, LotSize: 0.01},
			{Symbol: "ETHUSD-PERP", ExchangeSymbol: "ETHUSD", Underlying: "ETH", InstrumentType: "perpetual", ContractSize: 1, TickSize: 0.05, LotSize: 1},
		},
	}
	if instruments, ok := pairs[ul]; ok {
		return instruments, nil
	}
	return nil, nil
}

// SubscribeMarketData subscribes to the tickers topic for the given symbols
// (e.g. "BTCUSDT", "ETHUSDT").
func (b *BybitAdapter) SubscribeMarketData(_ context.Context, symbols []string, out chan<- adapter.MarketTick) error {
	b.out = out

	args := make([]string, 0, len(symbols))
	b.subsMu.Lock()
	for _, s := range symbols {
		topic := "tickers." + strings.ToUpper(s)
		args = append(args, topic)
		b.subs[topic] = true
	}
	b.subsMu.Unlock()

	req := bybitSubRequest{
		Op:    "subscribe",
		Args:  args,
		ReqID: fmt.Sprintf("sub_%d", b.nextID.Add(1)),
	}

	b.connMu.Lock()
	err := b.conn.WriteJSON(req)
	b.connMu.Unlock()
	if err != nil {
		return fmt.Errorf("bybit subscribe: %w", err)
	}

	log.Printf("[bybit] subscribed to %d topics", len(args))
	return nil
}

// UnsubscribeMarketData removes subscriptions for the given symbols.
func (b *BybitAdapter) UnsubscribeMarketData(_ context.Context, symbols []string) error {
	args := make([]string, 0, len(symbols))
	b.subsMu.Lock()
	for _, s := range symbols {
		topic := "tickers." + strings.ToUpper(s)
		args = append(args, topic)
		delete(b.subs, topic)
	}
	b.subsMu.Unlock()

	req := bybitSubRequest{
		Op:    "unsubscribe",
		Args:  args,
		ReqID: fmt.Sprintf("unsub_%d", b.nextID.Add(1)),
	}

	b.connMu.Lock()
	err := b.conn.WriteJSON(req)
	b.connMu.Unlock()
	return err
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (b *BybitAdapter) readLoop(ctx context.Context) {
	defer close(b.doneCh)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		_, msg, err := b.conn.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("[bybit] connection closed normally")
				return
			}
			log.Printf("[bybit] read error: %v -- attempting reconnect", err)
			b.reconnect(ctx)
			return
		}

		var envelope bybitWSMessage
		if err := json.Unmarshal(msg, &envelope); err != nil {
			log.Printf("[bybit] unmarshal error: %v", err)
			continue
		}

		// Handle subscription ack / pong responses.
		if envelope.Op != "" {
			if !envelope.Success && envelope.Op == "subscribe" {
				log.Printf("[bybit] subscribe failed: %s", envelope.RetMsg)
			}
			continue
		}

		// Process ticker push data.
		if strings.HasPrefix(envelope.Topic, "tickers.") && len(envelope.Data) > 0 {
			var ticker bybitTicker
			if err := json.Unmarshal(envelope.Data, &ticker); err != nil {
				log.Printf("[bybit] ticker unmarshal: %v", err)
				continue
			}
			b.handleTicker(&ticker, envelope.Ts)
		}
	}
}

func (b *BybitAdapter) handleTicker(t *bybitTicker, tsMs int64) {
	if b.out == nil {
		return
	}

	var ts time.Time
	if tsMs > 0 {
		ts = time.UnixMilli(tsMs)
	} else {
		ts = time.Now()
	}

	tick := adapter.MarketTick{
		InstrumentID: t.Symbol,
		Symbol:       t.Symbol,
		Exchange:     "bybit",
		Timestamp:    ts,
		BidPrice:     parseF64(t.Bid1Price),
		AskPrice:     parseF64(t.Ask1Price),
		LastPrice:    parseF64(t.LastPrice),
		MarkPrice:    parseF64(t.MarkPrice),
		IndexPrice:   parseF64(t.IndexPrice),
		BidSize:      parseF64(t.Bid1Size),
		AskSize:      parseF64(t.Ask1Size),
		Volume24h:    parseF64(t.Volume24h),
		OpenInterest: parseF64(t.OpenInterest),
	}

	// Non-blocking send so a slow consumer does not stall the read loop.
	select {
	case b.out <- tick:
	default:
		log.Printf("[bybit] tick channel full, dropping %s", t.Symbol)
	}
}

func (b *BybitAdapter) reconnect(ctx context.Context) {
	log.Printf("[bybit] starting reconnect loop")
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
		conn, _, err := dialer.DialContext(ctx, b.wsURL, http.Header{})
		if err != nil {
			log.Printf("[bybit] reconnect attempt %d failed: %v", attempt, err)
			continue
		}

		b.connMu.Lock()
		b.conn = conn
		b.connMu.Unlock()
		b.doneCh = make(chan struct{})

		log.Printf("[bybit] reconnected on attempt %d", attempt)

		// Resubscribe to all topics.
		b.subsMu.Lock()
		args := make([]string, 0, len(b.subs))
		for topic := range b.subs {
			args = append(args, topic)
		}
		b.subsMu.Unlock()

		if len(args) > 0 {
			req := bybitSubRequest{
				Op:    "subscribe",
				Args:  args,
				ReqID: fmt.Sprintf("resub_%d", b.nextID.Add(1)),
			}
			b.connMu.Lock()
			if err := b.conn.WriteJSON(req); err != nil {
				log.Printf("[bybit] resubscribe failed: %v", err)
			}
			b.connMu.Unlock()
		}

		go b.readLoop(ctx)
		return
	}
}
