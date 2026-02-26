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
// Binance message types
// ---------------------------------------------------------------------------

type binanceSubRequest struct {
	Method string   `json:"method"`
	Params []string `json:"params"`
	ID     int64    `json:"id"`
}

// binanceTicker24hr maps the fields from the 24hr individual symbol ticker.
type binanceTicker24hr struct {
	EventType   string `json:"e"` // "24hrTicker"
	EventTime   int64  `json:"E"`
	Symbol      string `json:"s"`
	BidPrice    string `json:"b"`
	BidQty      string `json:"B"`
	AskPrice    string `json:"a"`
	AskQty      string `json:"A"`
	LastPrice   string `json:"c"`
	LastQty     string `json:"Q"`
	Volume      string `json:"v"` // base asset volume
	QuoteVolume string `json:"q"` // quote asset volume
	OpenPrice   string `json:"o"`
	HighPrice   string `json:"h"`
	LowPrice    string `json:"l"`
}

// ---------------------------------------------------------------------------
// BinanceAdapter
// ---------------------------------------------------------------------------

// BinanceAdapter streams market data from the Binance WebSocket API.
type BinanceAdapter struct {
	wsURL  string

	conn     *websocket.Conn
	connMu   sync.Mutex
	nextID   atomic.Int64
	out      chan<- adapter.MarketTick
	subs     map[string]bool
	subsMu   sync.Mutex

	doneCh   chan struct{}
	cancelFn context.CancelFunc
}

// NewBinanceAdapter creates a new Binance adapter with the given WebSocket URL.
func NewBinanceAdapter(wsURL string) *BinanceAdapter {
	return &BinanceAdapter{
		wsURL: wsURL,
		subs:  make(map[string]bool),
	}
}

func (b *BinanceAdapter) Name() string { return "binance" }

// Connect establishes the WebSocket connection and starts the read loop.
func (b *BinanceAdapter) Connect(ctx context.Context) error {
	b.connMu.Lock()
	defer b.connMu.Unlock()

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, b.wsURL, http.Header{})
	if err != nil {
		return fmt.Errorf("binance dial: %w", err)
	}
	b.conn = conn
	b.doneCh = make(chan struct{})

	innerCtx, cancel := context.WithCancel(context.Background())
	b.cancelFn = cancel

	go b.readLoop(innerCtx)

	log.Printf("[binance] connected to %s", b.wsURL)
	return nil
}

// Disconnect closes the WebSocket connection.
func (b *BinanceAdapter) Disconnect(_ context.Context) error {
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
			log.Printf("[binance] close write error: %v", err)
		}
		return b.conn.Close()
	}
	return nil
}

// Instruments returns a static list of commonly-traded spot pairs.
// For a production system this would call Binance's REST API.
func (b *BinanceAdapter) Instruments(_ context.Context, underlying string) ([]adapter.Instrument, error) {
	ul := strings.ToUpper(underlying)
	// Return common pairs for the requested underlying.
	pairs := map[string][]adapter.Instrument{
		"BTC": {
			{Symbol: "BTCUSDT", ExchangeSymbol: "btcusdt", Underlying: "BTC", InstrumentType: "spot", ContractSize: 1, TickSize: 0.01, LotSize: 0.00001},
			{Symbol: "BTCBUSD", ExchangeSymbol: "btcbusd", Underlying: "BTC", InstrumentType: "spot", ContractSize: 1, TickSize: 0.01, LotSize: 0.00001},
		},
		"ETH": {
			{Symbol: "ETHUSDT", ExchangeSymbol: "ethusdt", Underlying: "ETH", InstrumentType: "spot", ContractSize: 1, TickSize: 0.01, LotSize: 0.0001},
			{Symbol: "ETHBTC", ExchangeSymbol: "ethbtc", Underlying: "ETH", InstrumentType: "spot", ContractSize: 1, TickSize: 0.00000001, LotSize: 0.0001},
		},
	}
	if instruments, ok := pairs[ul]; ok {
		return instruments, nil
	}
	return nil, nil
}

// SubscribeMarketData subscribes to 24hr ticker streams for the given symbols.
// Symbols should be lowercase Binance pair names such as "btcusdt".
func (b *BinanceAdapter) SubscribeMarketData(_ context.Context, symbols []string, out chan<- adapter.MarketTick) error {
	b.out = out

	params := make([]string, 0, len(symbols))
	b.subsMu.Lock()
	for _, s := range symbols {
		stream := strings.ToLower(s) + "@ticker"
		params = append(params, stream)
		b.subs[stream] = true
	}
	b.subsMu.Unlock()

	req := binanceSubRequest{
		Method: "SUBSCRIBE",
		Params: params,
		ID:     b.nextID.Add(1),
	}

	b.connMu.Lock()
	err := b.conn.WriteJSON(req)
	b.connMu.Unlock()
	if err != nil {
		return fmt.Errorf("binance subscribe: %w", err)
	}

	log.Printf("[binance] subscribed to %d streams", len(params))
	return nil
}

// UnsubscribeMarketData removes subscriptions for the given symbols.
func (b *BinanceAdapter) UnsubscribeMarketData(_ context.Context, symbols []string) error {
	params := make([]string, 0, len(symbols))
	b.subsMu.Lock()
	for _, s := range symbols {
		stream := strings.ToLower(s) + "@ticker"
		params = append(params, stream)
		delete(b.subs, stream)
	}
	b.subsMu.Unlock()

	req := binanceSubRequest{
		Method: "UNSUBSCRIBE",
		Params: params,
		ID:     b.nextID.Add(1),
	}

	b.connMu.Lock()
	err := b.conn.WriteJSON(req)
	b.connMu.Unlock()
	return err
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (b *BinanceAdapter) readLoop(ctx context.Context) {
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
				log.Printf("[binance] connection closed normally")
				return
			}
			log.Printf("[binance] read error: %v -- attempting reconnect", err)
			b.reconnect(ctx)
			return
		}

		var ticker binanceTicker24hr
		if err := json.Unmarshal(msg, &ticker); err != nil {
			// Could be a subscription ack or other control message; skip.
			continue
		}
		if ticker.EventType != "24hrTicker" {
			continue
		}

		b.handleTicker(&ticker)
	}
}

func (b *BinanceAdapter) handleTicker(t *binanceTicker24hr) {
	if b.out == nil {
		return
	}

	tick := adapter.MarketTick{
		InstrumentID: strings.ToUpper(t.Symbol),
		Symbol:       strings.ToUpper(t.Symbol),
		Exchange:     "binance",
		Timestamp:    time.UnixMilli(t.EventTime),
		BidPrice:     parseF64(t.BidPrice),
		AskPrice:     parseF64(t.AskPrice),
		LastPrice:    parseF64(t.LastPrice),
		BidSize:      parseF64(t.BidQty),
		AskSize:      parseF64(t.AskQty),
		LastSize:     parseF64(t.LastQty),
		Volume24h:    parseF64(t.Volume),
	}

	select {
	case b.out <- tick:
	default:
		log.Printf("[binance] tick channel full, dropping %s", t.Symbol)
	}
}

func (b *BinanceAdapter) reconnect(ctx context.Context) {
	log.Printf("[binance] starting reconnect loop")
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
			log.Printf("[binance] reconnect attempt %d failed: %v", attempt, err)
			continue
		}

		b.connMu.Lock()
		b.conn = conn
		b.connMu.Unlock()
		b.doneCh = make(chan struct{})

		log.Printf("[binance] reconnected on attempt %d", attempt)

		// Resubscribe.
		b.subsMu.Lock()
		params := make([]string, 0, len(b.subs))
		for s := range b.subs {
			params = append(params, s)
		}
		b.subsMu.Unlock()

		if len(params) > 0 {
			req := binanceSubRequest{
				Method: "SUBSCRIBE",
				Params: params,
				ID:     b.nextID.Add(1),
			}
			b.connMu.Lock()
			if err := b.conn.WriteJSON(req); err != nil {
				log.Printf("[binance] resubscribe failed: %v", err)
			}
			b.connMu.Unlock()
		}

		go b.readLoop(ctx)
		return
	}
}

// parseF64 converts a JSON string number to *float64. Returns nil on error.
func parseF64(s string) *float64 {
	if s == "" {
		return nil
	}
	var v float64
	if _, err := fmt.Sscanf(s, "%f", &v); err != nil {
		return nil
	}
	return &v
}
