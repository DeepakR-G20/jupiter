package crypto

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// OKX message types
// ---------------------------------------------------------------------------

type okxSubArg struct {
	Channel string `json:"channel"`
	InstID  string `json:"instId"`
}

type okxSubRequest struct {
	Op   string      `json:"op"`
	Args []okxSubArg `json:"args"`
}

// okxWSMessage is the outer envelope for all push data messages from OKX.
type okxWSMessage struct {
	Arg  *okxSubArg        `json:"arg,omitempty"`
	Data []json.RawMessage `json:"data,omitempty"`
	// Event and code are present for subscription confirmations / errors.
	Event string `json:"event,omitempty"`
	Code  string `json:"code,omitempty"`
	Msg   string `json:"msg,omitempty"`
}

// okxTicker maps the relevant fields from the OKX tickers channel.
type okxTicker struct {
	InstID   string `json:"instId"`
	Last     string `json:"last"`
	BestBid  string `json:"bestBid"`
	BestAsk  string `json:"bestAsk"`
	BidSz    string `json:"bidSz"`
	AskSz    string `json:"askSz"`
	Vol24h   string `json:"vol24h"`
	Open24h  string `json:"open24h"`
	High24h  string `json:"high24h"`
	Low24h   string `json:"low24h"`
	Ts       string `json:"ts"`
	InstType string `json:"instType"`
}

// ---------------------------------------------------------------------------
// OKXAdapter
// ---------------------------------------------------------------------------

// OKXAdapter streams market data from the OKX public WebSocket API.
type OKXAdapter struct {
	wsURL string

	conn     *websocket.Conn
	connMu   sync.Mutex
	out      chan<- adapter.MarketTick
	subs     map[string]bool // keyed by instId
	subsMu   sync.Mutex

	doneCh   chan struct{}
	cancelFn context.CancelFunc
}

// NewOKXAdapter creates a new OKX adapter with the given WebSocket URL.
// Use wss://ws.okx.com:8443/ws/v5/public for production.
func NewOKXAdapter(wsURL string) *OKXAdapter {
	return &OKXAdapter{
		wsURL: wsURL,
		subs:  make(map[string]bool),
	}
}

func (o *OKXAdapter) Name() string { return "okx" }

// Connect establishes the WebSocket connection and starts the read loop.
func (o *OKXAdapter) Connect(ctx context.Context) error {
	o.connMu.Lock()
	defer o.connMu.Unlock()

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, o.wsURL, http.Header{})
	if err != nil {
		return fmt.Errorf("okx dial: %w", err)
	}
	o.conn = conn
	o.doneCh = make(chan struct{})

	innerCtx, cancel := context.WithCancel(context.Background())
	o.cancelFn = cancel

	go o.readLoop(innerCtx)

	log.Printf("[okx] connected to %s", o.wsURL)
	return nil
}

// Disconnect closes the WebSocket connection.
func (o *OKXAdapter) Disconnect(_ context.Context) error {
	if o.cancelFn != nil {
		o.cancelFn()
	}
	o.connMu.Lock()
	defer o.connMu.Unlock()
	if o.conn != nil {
		err := o.conn.WriteMessage(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		)
		if err != nil {
			log.Printf("[okx] close write error: %v", err)
		}
		return o.conn.Close()
	}
	return nil
}

// Instruments returns a static list of commonly-traded instruments.
// For a production system this would call OKX's REST API
// (GET /api/v5/public/instruments).
func (o *OKXAdapter) Instruments(_ context.Context, underlying string) ([]adapter.Instrument, error) {
	ul := strings.ToUpper(underlying)
	pairs := map[string][]adapter.Instrument{
		"BTC": {
			{Symbol: "BTC-USDT", ExchangeSymbol: "BTC-USDT", Underlying: "BTC", InstrumentType: "spot", ContractSize: 1, TickSize: 0.1, LotSize: 0.00000001},
			{Symbol: "BTC-USDT-SWAP", ExchangeSymbol: "BTC-USDT-SWAP", Underlying: "BTC", InstrumentType: "perpetual", ContractSize: 0.01, TickSize: 0.1, LotSize: 1},
			{Symbol: "BTC-USD-SWAP", ExchangeSymbol: "BTC-USD-SWAP", Underlying: "BTC", InstrumentType: "perpetual", ContractSize: 100, TickSize: 0.1, LotSize: 1},
		},
		"ETH": {
			{Symbol: "ETH-USDT", ExchangeSymbol: "ETH-USDT", Underlying: "ETH", InstrumentType: "spot", ContractSize: 1, TickSize: 0.01, LotSize: 0.000001},
			{Symbol: "ETH-USDT-SWAP", ExchangeSymbol: "ETH-USDT-SWAP", Underlying: "ETH", InstrumentType: "perpetual", ContractSize: 0.1, TickSize: 0.01, LotSize: 1},
			{Symbol: "ETH-USD-SWAP", ExchangeSymbol: "ETH-USD-SWAP", Underlying: "ETH", InstrumentType: "perpetual", ContractSize: 10, TickSize: 0.01, LotSize: 1},
		},
	}
	if instruments, ok := pairs[ul]; ok {
		return instruments, nil
	}
	return nil, nil
}

// SubscribeMarketData subscribes to the tickers channel for the given
// instrument IDs (e.g. "BTC-USDT", "ETH-USDT-SWAP").
func (o *OKXAdapter) SubscribeMarketData(_ context.Context, symbols []string, out chan<- adapter.MarketTick) error {
	o.out = out

	args := make([]okxSubArg, 0, len(symbols))
	o.subsMu.Lock()
	for _, s := range symbols {
		args = append(args, okxSubArg{Channel: "tickers", InstID: s})
		o.subs[s] = true
	}
	o.subsMu.Unlock()

	req := okxSubRequest{
		Op:   "subscribe",
		Args: args,
	}

	o.connMu.Lock()
	err := o.conn.WriteJSON(req)
	o.connMu.Unlock()
	if err != nil {
		return fmt.Errorf("okx subscribe: %w", err)
	}

	log.Printf("[okx] subscribed to %d instruments", len(args))
	return nil
}

// UnsubscribeMarketData removes subscriptions for the given instrument IDs.
func (o *OKXAdapter) UnsubscribeMarketData(_ context.Context, symbols []string) error {
	args := make([]okxSubArg, 0, len(symbols))
	o.subsMu.Lock()
	for _, s := range symbols {
		args = append(args, okxSubArg{Channel: "tickers", InstID: s})
		delete(o.subs, s)
	}
	o.subsMu.Unlock()

	req := okxSubRequest{
		Op:   "unsubscribe",
		Args: args,
	}

	o.connMu.Lock()
	err := o.conn.WriteJSON(req)
	o.connMu.Unlock()
	return err
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (o *OKXAdapter) readLoop(ctx context.Context) {
	defer close(o.doneCh)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		_, msg, err := o.conn.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("[okx] connection closed normally")
				return
			}
			log.Printf("[okx] read error: %v -- attempting reconnect", err)
			o.reconnect(ctx)
			return
		}

		// OKX sends "pong" as a plain string in response to "ping".
		if string(msg) == "pong" {
			continue
		}

		var envelope okxWSMessage
		if err := json.Unmarshal(msg, &envelope); err != nil {
			log.Printf("[okx] unmarshal error: %v", err)
			continue
		}

		// Subscription confirmations / errors have an "event" field.
		if envelope.Event != "" {
			if envelope.Event == "error" {
				log.Printf("[okx] error event: code=%s msg=%s", envelope.Code, envelope.Msg)
			}
			continue
		}

		// Process ticker data.
		if envelope.Arg != nil && envelope.Arg.Channel == "tickers" && len(envelope.Data) > 0 {
			for _, raw := range envelope.Data {
				var ticker okxTicker
				if err := json.Unmarshal(raw, &ticker); err != nil {
					log.Printf("[okx] ticker unmarshal: %v", err)
					continue
				}
				o.handleTicker(&ticker)
			}
		}
	}
}

func (o *OKXAdapter) handleTicker(t *okxTicker) {
	if o.out == nil {
		return
	}

	// Parse the timestamp (OKX sends milliseconds since epoch as a string).
	var ts time.Time
	if tsVal := parseF64(t.Ts); tsVal != nil {
		ts = time.UnixMilli(int64(*tsVal))
	} else {
		ts = time.Now()
	}

	tick := adapter.MarketTick{
		InstrumentID: t.InstID,
		Symbol:       t.InstID,
		Exchange:     "okx",
		Timestamp:    ts,
		BidPrice:     parseF64(t.BestBid),
		AskPrice:     parseF64(t.BestAsk),
		LastPrice:    parseF64(t.Last),
		BidSize:      parseF64(t.BidSz),
		AskSize:      parseF64(t.AskSz),
		Volume24h:    parseF64(t.Vol24h),
	}

	// Non-blocking send so a slow consumer does not stall the read loop.
	select {
	case o.out <- tick:
	default:
		log.Printf("[okx] tick channel full, dropping %s", t.InstID)
	}
}

func (o *OKXAdapter) reconnect(ctx context.Context) {
	log.Printf("[okx] starting reconnect loop")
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
		conn, _, err := dialer.DialContext(ctx, o.wsURL, http.Header{})
		if err != nil {
			log.Printf("[okx] reconnect attempt %d failed: %v", attempt, err)
			continue
		}

		o.connMu.Lock()
		o.conn = conn
		o.connMu.Unlock()
		o.doneCh = make(chan struct{})

		log.Printf("[okx] reconnected on attempt %d", attempt)

		// Resubscribe to all instruments.
		o.subsMu.Lock()
		args := make([]okxSubArg, 0, len(o.subs))
		for instID := range o.subs {
			args = append(args, okxSubArg{Channel: "tickers", InstID: instID})
		}
		o.subsMu.Unlock()

		if len(args) > 0 {
			req := okxSubRequest{
				Op:   "subscribe",
				Args: args,
			}
			o.connMu.Lock()
			if err := o.conn.WriteJSON(req); err != nil {
				log.Printf("[okx] resubscribe failed: %v", err)
			}
			o.connMu.Unlock()
		}

		go o.readLoop(ctx)
		return
	}
}
