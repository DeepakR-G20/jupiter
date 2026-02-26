// Package traditional provides exchange adapters for traditional finance venues
// (CME, ICE, CBOE, etc.) that communicate via the FIX (Financial Information
// eXchange) protocol.
//
// The FIX protocol is the industry-standard messaging format used by exchanges,
// broker-dealers, and buy-side institutions for electronic trading. Messages are
// encoded as sequences of tag=value pairs delimited by SOH (0x01).
//
// This package provides a base FIX adapter (FIXBaseAdapter) that concrete
// exchange adapters embed and extend. In production, the low-level TCP/TLS
// session management would be handled by a FIX engine such as quickfixgo; the
// current implementation provides the structural skeleton and message types so
// that exchange-specific logic can be developed and tested against the adapter
// interfaces before the engine is integrated.
package traditional

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jupiter-trading/jupiter/services/marketdata/internal/adapter"
)

// ---------------------------------------------------------------------------
// FIX protocol version constants
// ---------------------------------------------------------------------------

const (
	// FIXVersion42 is FIX 4.2, used by many legacy exchange gateways.
	FIXVersion42 = "FIX.4.2"
	// FIXVersion44 is FIX 4.4, used by CME Globex and many modern venues.
	FIXVersion44 = "FIX.4.4"
	// FIXT11 is the FIXT (transport) layer for FIX 5.0, used by some newer
	// exchange platforms.
	FIXT11 = "FIXT.1.1"
)

// ---------------------------------------------------------------------------
// FIX message type constants (tag 35)
// ---------------------------------------------------------------------------

const (
	MsgTypeLogon              = "A"
	MsgTypeLogout             = "5"
	MsgTypeHeartbeat          = "0"
	MsgTypeTestRequest        = "1"
	MsgTypeResendRequest      = "2"
	MsgTypeReject             = "3"
	MsgTypeSequenceReset      = "4"
	MsgTypeNewOrderSingle     = "D"
	MsgTypeOrderCancelRequest = "F"
	MsgTypeExecutionReport    = "8"
	MsgTypeMarketDataRequest  = "V"
	MsgTypeMarketDataSnapshot = "W"
	MsgTypeMarketDataIncr     = "X"
	MsgTypeSecurityDefReq     = "c"
	MsgTypeSecurityDef        = "d"
)

// ---------------------------------------------------------------------------
// Common FIX tag numbers
// ---------------------------------------------------------------------------

const (
	TagBeginString       = 8
	TagBodyLength        = 9
	TagMsgType           = 35
	TagSenderCompID      = 49
	TagTargetCompID      = 56
	TagMsgSeqNum         = 34
	TagSendingTime       = 52
	TagCheckSum          = 10
	TagEncryptMethod     = 98
	TagHeartBtInt        = 108
	TagUsername          = 553
	TagPassword          = 554
	TagText              = 58
	TagClOrdID           = 11
	TagOrderID           = 37
	TagSymbol            = 55
	TagSide              = 54
	TagOrderQty          = 38
	TagOrdType           = 40
	TagPrice             = 44
	TagTimeInForce       = 59
	TagExecType          = 150
	TagOrdStatus         = 39
	TagCumQty            = 14
	TagAvgPx             = 6
	TagLeavesQty         = 151
	TagLastPx            = 31
	TagLastQty           = 32
	TagMDReqID           = 262
	TagSubscriptionType  = 263
	TagMarketDepth       = 264
	TagMDEntryType       = 269
	TagMDEntryPx         = 270
	TagMDEntrySz         = 271
	TagSecurityReqID     = 320
	TagSecurityExchange  = 207
	TagSecurityType      = 167
	TagMaturityMonthYear = 200
)

// ---------------------------------------------------------------------------
// FIX SOH delimiter (used between tag=value fields)
// ---------------------------------------------------------------------------

const fixSOH = "\x01"

// ---------------------------------------------------------------------------
// FIXConfig
// ---------------------------------------------------------------------------

// FIXConfig holds connection settings for a FIX session.
type FIXConfig struct {
	// SenderCompID identifies this application to the exchange.
	SenderCompID string
	// TargetCompID identifies the exchange / counterparty.
	TargetCompID string
	// FIXVersion is the protocol version string (e.g. "FIX.4.4").
	FIXVersion string
	// Host is the exchange FIX gateway hostname or IP.
	Host string
	// Port is the exchange FIX gateway TCP port.
	Port int
	// HeartbeatInterval is the expected interval (in seconds) between
	// heartbeat messages. Typical values are 30 or 60.
	HeartbeatInterval int
	// ReconnectDelay is the initial delay before attempting reconnection
	// after a dropped session. Exponential backoff is applied on top.
	ReconnectDelay time.Duration
	// UseTLS enables TLS for the TCP connection. Most production FIX
	// gateways require TLS.
	UseTLS bool
	// Username is used in the Logon message (tag 553) when the exchange
	// requires credential-based authentication.
	Username string
	// Password is used in the Logon message (tag 554).
	Password string
}

// ---------------------------------------------------------------------------
// FIXMessage — tag-value message representation
// ---------------------------------------------------------------------------

// FIXField represents a single tag=value field in a FIX message.
type FIXField struct {
	Tag   int
	Value string
}

// FIXMessage is a simplified representation of a FIX protocol message as an
// ordered list of tag=value fields. In production, this would be replaced by
// the quickfixgo message type; this struct exists so that the adapter skeleton
// can construct, serialise, and parse FIX messages without an external dependency.
type FIXMessage struct {
	Fields []FIXField
}

// NewFIXMessage creates a new empty FIX message.
func NewFIXMessage() *FIXMessage {
	return &FIXMessage{}
}

// SetField adds or replaces a field in the message. If the tag already exists,
// its value is updated; otherwise the field is appended.
func (m *FIXMessage) SetField(tag int, value string) {
	for i, f := range m.Fields {
		if f.Tag == tag {
			m.Fields[i].Value = value
			return
		}
	}
	m.Fields = append(m.Fields, FIXField{Tag: tag, Value: value})
}

// SetInt is a convenience wrapper for integer-valued fields.
func (m *FIXMessage) SetInt(tag int, value int) {
	m.SetField(tag, strconv.Itoa(value))
}

// SetFloat is a convenience wrapper for float-valued fields.
func (m *FIXMessage) SetFloat(tag int, value float64) {
	m.SetField(tag, strconv.FormatFloat(value, 'f', -1, 64))
}

// GetField returns the value of the first field with the given tag, or empty
// string if not found.
func (m *FIXMessage) GetField(tag int) string {
	for _, f := range m.Fields {
		if f.Tag == tag {
			return f.Value
		}
	}
	return ""
}

// MsgType returns the value of tag 35 (MsgType).
func (m *FIXMessage) MsgType() string {
	return m.GetField(TagMsgType)
}

// Encode serialises the FIX message into the standard tag=value|SOH format,
// prepending BeginString (8) and BodyLength (9) and appending CheckSum (10).
func (m *FIXMessage) Encode(fixVersion string) []byte {
	// Build the body (everything except tags 8, 9, and 10).
	var body strings.Builder
	for _, f := range m.Fields {
		if f.Tag == TagBeginString || f.Tag == TagBodyLength || f.Tag == TagCheckSum {
			continue
		}
		body.WriteString(strconv.Itoa(f.Tag))
		body.WriteByte('=')
		body.WriteString(f.Value)
		body.WriteString(fixSOH)
	}

	bodyStr := body.String()
	bodyLen := len(bodyStr)

	// Construct the full message: 8=version|9=length|body|10=checksum
	var full strings.Builder
	full.WriteString(fmt.Sprintf("8=%s%s9=%d%s%s", fixVersion, fixSOH, bodyLen, fixSOH, bodyStr))

	// Calculate the checksum (sum of all bytes mod 256, zero-padded to 3 digits).
	sum := 0
	for i := 0; i < full.Len(); i++ {
		sum += int(full.String()[i])
	}
	checksum := sum % 256

	full.WriteString(fmt.Sprintf("10=%03d%s", checksum, fixSOH))
	return []byte(full.String())
}

// ParseFIXMessage parses a raw FIX message (SOH-delimited tag=value pairs)
// into a FIXMessage struct. This is a simplified parser suitable for the
// adapter skeleton; a production parser would validate checksums, body length,
// and handle repeating groups.
func ParseFIXMessage(raw []byte) (*FIXMessage, error) {
	msg := NewFIXMessage()
	parts := strings.Split(string(raw), fixSOH)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eqIdx := strings.IndexByte(part, '=')
		if eqIdx < 0 {
			continue
		}
		tag, err := strconv.Atoi(part[:eqIdx])
		if err != nil {
			return nil, fmt.Errorf("invalid FIX tag %q: %w", part[:eqIdx], err)
		}
		value := part[eqIdx+1:]
		msg.Fields = append(msg.Fields, FIXField{Tag: tag, Value: value})
	}
	return msg, nil
}

// ---------------------------------------------------------------------------
// FIX message constructors
// ---------------------------------------------------------------------------

// NewLogonMessage creates a FIX Logon (35=A) message with the supplied
// heartbeat interval and optional credentials.
func NewLogonMessage(config FIXConfig, seqNum int) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeLogon)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	m.SetInt(TagEncryptMethod, 0)
	m.SetInt(TagHeartBtInt, config.HeartbeatInterval)
	if config.Username != "" {
		m.SetField(TagUsername, config.Username)
	}
	if config.Password != "" {
		m.SetField(TagPassword, config.Password)
	}
	return m
}

// NewLogoutMessage creates a FIX Logout (35=5) message.
func NewLogoutMessage(config FIXConfig, seqNum int, text string) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeLogout)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	if text != "" {
		m.SetField(TagText, text)
	}
	return m
}

// NewHeartbeatMessage creates a FIX Heartbeat (35=0) message.
func NewHeartbeatMessage(config FIXConfig, seqNum int) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeHeartbeat)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	return m
}

// NewMarketDataRequestMessage creates a FIX Market Data Request (35=V).
// subscriptionType: 1 = subscribe, 2 = unsubscribe.
// mdEntryTypes: list of MDEntryType values (0=Bid, 1=Offer, 2=Trade).
func NewMarketDataRequestMessage(config FIXConfig, seqNum int, reqID string, symbols []string, subscriptionType int, mdEntryTypes []string, depth int) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeMarketDataRequest)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	m.SetField(TagMDReqID, reqID)
	m.SetInt(TagSubscriptionType, subscriptionType)
	m.SetInt(TagMarketDepth, depth)

	// Number of MDEntryType values (tag 267).
	m.SetInt(267, len(mdEntryTypes))
	for _, et := range mdEntryTypes {
		m.SetField(TagMDEntryType, et)
	}

	// Number of related symbols (tag 146).
	m.SetInt(146, len(symbols))
	for _, sym := range symbols {
		m.SetField(TagSymbol, sym)
	}

	return m
}

// NewNewOrderSingleMessage creates a FIX New Order Single (35=D).
func NewNewOrderSingleMessage(config FIXConfig, seqNum int, req adapter.PlaceOrderRequest) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeNewOrderSingle)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))

	// Client order ID.
	clOrdID := req.ClientOrderID
	if clOrdID == "" {
		clOrdID = fmt.Sprintf("ORD-%d", time.Now().UnixNano())
	}
	m.SetField(TagClOrdID, clOrdID)

	// Symbol.
	m.SetField(TagSymbol, req.Symbol)

	// Side: 1=Buy, 2=Sell.
	if req.Direction == "buy" {
		m.SetField(TagSide, "1")
	} else {
		m.SetField(TagSide, "2")
	}

	// Order type: 1=Market, 2=Limit.
	switch req.OrderType {
	case "market":
		m.SetField(TagOrdType, "1")
	case "limit":
		m.SetField(TagOrdType, "2")
		m.SetFloat(TagPrice, req.Price)
	default:
		m.SetField(TagOrdType, "2")
		m.SetFloat(TagPrice, req.Price)
	}

	m.SetFloat(TagOrderQty, req.Quantity)

	// Time in force: 0=Day, 1=GTC, 3=IOC, 4=FOK.
	switch req.TimeInForce {
	case "GTC":
		m.SetField(TagTimeInForce, "1")
	case "IOC":
		m.SetField(TagTimeInForce, "3")
	case "FOK":
		m.SetField(TagTimeInForce, "4")
	default:
		m.SetField(TagTimeInForce, "0")
	}

	// TransactTime (tag 60).
	m.SetField(60, time.Now().UTC().Format("20060102-15:04:05.000"))

	return m
}

// NewOrderCancelRequestMessage creates a FIX Order Cancel Request (35=F).
func NewOrderCancelRequestMessage(config FIXConfig, seqNum int, origOrderID, clOrdID, symbol string) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeOrderCancelRequest)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	m.SetField(41, origOrderID)        // OrigClOrdID
	m.SetField(TagClOrdID, clOrdID)    // new ClOrdID for the cancel
	m.SetField(TagSymbol, symbol)
	m.SetField(60, time.Now().UTC().Format("20060102-15:04:05.000")) // TransactTime
	return m
}

// NewSecurityDefinitionRequestMessage creates a FIX Security Definition
// Request (35=c). Used by CME and other exchanges to query available
// instruments.
func NewSecurityDefinitionRequestMessage(config FIXConfig, seqNum int, reqID string, securityType string, exchange string) *FIXMessage {
	m := NewFIXMessage()
	m.SetField(TagMsgType, MsgTypeSecurityDefReq)
	m.SetField(TagSenderCompID, config.SenderCompID)
	m.SetField(TagTargetCompID, config.TargetCompID)
	m.SetInt(TagMsgSeqNum, seqNum)
	m.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	m.SetField(TagSecurityReqID, reqID)
	// SecurityRequestType (tag 321): 3 = Request list of securities.
	m.SetInt(321, 3)
	if securityType != "" {
		m.SetField(TagSecurityType, securityType)
	}
	if exchange != "" {
		m.SetField(TagSecurityExchange, exchange)
	}
	return m
}

// ---------------------------------------------------------------------------
// FIXSession
// ---------------------------------------------------------------------------

// FIXSession represents a FIX protocol session. In production, session
// management (logon, sequence number persistence, message recovery) would be
// handled by the quickfixgo engine. This struct captures the session state
// that the adapter skeleton needs.
type FIXSession struct {
	config    FIXConfig
	connected bool
	mu        sync.Mutex
	seqNum    atomic.Int64

	// tickCh receives decoded market data ticks from the message handler.
	tickCh chan adapter.MarketTick

	// Callbacks invoked on session-level events. Concrete adapters can set
	// these to perform exchange-specific actions on logon/logout.
	onLogon  func()
	onLogout func()

	// stopCh is closed to signal the heartbeat goroutine to exit.
	stopCh chan struct{}
	logger *log.Logger
}

// NewFIXSession creates a new FIX session with the given configuration.
func NewFIXSession(config FIXConfig) *FIXSession {
	s := &FIXSession{
		config: config,
		tickCh: make(chan adapter.MarketTick, 4096),
		logger: log.Default(),
	}
	s.seqNum.Store(1)
	return s
}

// NextSeqNum returns the next outbound sequence number and increments the
// internal counter.
func (s *FIXSession) NextSeqNum() int {
	return int(s.seqNum.Add(1) - 1)
}

// Config returns a copy of the session's FIX configuration.
func (s *FIXSession) Config() FIXConfig {
	return s.config
}

// IsConnected returns whether the session is currently connected.
func (s *FIXSession) IsConnected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected
}

// Connect simulates establishing the FIX TCP/TLS connection and performing
// the Logon handshake. In production, this would:
//  1. Open a TCP connection (with TLS if configured).
//  2. Send a Logon message (35=A) with credentials and heartbeat interval.
//  3. Wait for the Logon acknowledgement from the exchange.
//  4. Start the heartbeat goroutine.
//
// The current implementation logs the connection attempt, sets the connected
// flag, and starts the heartbeat goroutine so that the adapter structure is
// exercised.
func (s *FIXSession) Connect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.connected {
		return fmt.Errorf("FIX session already connected")
	}

	// Build and "send" the Logon message.
	logon := NewLogonMessage(s.config, s.NextSeqNum())
	encoded := logon.Encode(s.config.FIXVersion)

	s.logger.Printf("[fix-session] connecting to %s:%d (%s) SenderCompID=%s TargetCompID=%s TLS=%v",
		s.config.Host, s.config.Port, s.config.FIXVersion,
		s.config.SenderCompID, s.config.TargetCompID, s.config.UseTLS)
	s.logger.Printf("[fix-session] logon message (%d bytes): sent (simulated)", len(encoded))

	// In production: dial TCP, send logon, await ack.
	// For the skeleton, we mark as connected immediately.
	s.connected = true

	// Start heartbeat goroutine.
	s.stopCh = make(chan struct{})
	go s.heartbeatLoop()

	if s.onLogon != nil {
		s.onLogon()
	}

	s.logger.Printf("[fix-session] session established successfully")
	return nil
}

// Disconnect sends a Logout message and tears down the session.
func (s *FIXSession) Disconnect(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.connected {
		return nil
	}

	// Build and "send" the Logout message.
	logout := NewLogoutMessage(s.config, s.NextSeqNum(), "normal disconnect")
	encoded := logout.Encode(s.config.FIXVersion)
	s.logger.Printf("[fix-session] logout message (%d bytes): sent (simulated)", len(encoded))

	// Stop the heartbeat goroutine.
	if s.stopCh != nil {
		close(s.stopCh)
	}

	s.connected = false

	if s.onLogout != nil {
		s.onLogout()
	}

	s.logger.Printf("[fix-session] session disconnected")
	return nil
}

// SendMessage simulates sending a FIX message over the session. In production,
// this would write the encoded bytes to the TCP connection.
func (s *FIXSession) SendMessage(msg *FIXMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.connected {
		return fmt.Errorf("FIX session not connected")
	}

	encoded := msg.Encode(s.config.FIXVersion)
	s.logger.Printf("[fix-session] sending message type=%s seq=%s (%d bytes)",
		msg.MsgType(), msg.GetField(TagMsgSeqNum), len(encoded))

	// In production: write encoded bytes to the TCP connection.
	return nil
}

// heartbeatLoop sends periodic heartbeat messages at the configured interval.
// This runs as a goroutine and exits when stopCh is closed.
func (s *FIXSession) heartbeatLoop() {
	if s.config.HeartbeatInterval <= 0 {
		return
	}
	ticker := time.NewTicker(time.Duration(s.config.HeartbeatInterval) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			s.logger.Printf("[fix-session] heartbeat loop stopped")
			return
		case <-ticker.C:
			hb := NewHeartbeatMessage(s.config, s.NextSeqNum())
			if err := s.SendMessage(hb); err != nil {
				s.logger.Printf("[fix-session] heartbeat send error: %v", err)
			}
		}
	}
}

// HandleIncoming processes an incoming FIX message from the exchange. In
// production, this would be called from the TCP read loop. The method
// dispatches to the appropriate handler based on message type.
func (s *FIXSession) HandleIncoming(msg *FIXMessage) {
	msgType := msg.MsgType()
	s.logger.Printf("[fix-session] received message type=%s", msgType)

	switch msgType {
	case MsgTypeHeartbeat:
		// No action needed for incoming heartbeats.
		s.logger.Printf("[fix-session] heartbeat received from counterparty")

	case MsgTypeTestRequest:
		// Respond with a heartbeat carrying the TestReqID.
		testReqID := msg.GetField(112)
		hb := NewHeartbeatMessage(s.config, s.NextSeqNum())
		hb.SetField(112, testReqID)
		if err := s.SendMessage(hb); err != nil {
			s.logger.Printf("[fix-session] error responding to test request: %v", err)
		}

	case MsgTypeLogout:
		s.logger.Printf("[fix-session] logout received: %s", msg.GetField(TagText))
		s.mu.Lock()
		s.connected = false
		s.mu.Unlock()
		if s.onLogout != nil {
			s.onLogout()
		}

	case MsgTypeMarketDataSnapshot, MsgTypeMarketDataIncr:
		s.handleMarketData(msg)

	case MsgTypeExecutionReport:
		s.handleExecutionReport(msg)

	case MsgTypeReject:
		s.logger.Printf("[fix-session] session reject: tag=%s reason=%s text=%s",
			msg.GetField(371), msg.GetField(373), msg.GetField(TagText))

	default:
		s.logger.Printf("[fix-session] unhandled message type: %s", msgType)
	}
}

// handleMarketData extracts market data from a Market Data Snapshot or
// Incremental Refresh message and publishes it to the tick channel.
func (s *FIXSession) handleMarketData(msg *FIXMessage) {
	symbol := msg.GetField(TagSymbol)
	if symbol == "" {
		s.logger.Printf("[fix-session] market data message missing symbol")
		return
	}

	tick := adapter.MarketTick{
		InstrumentID: symbol,
		Symbol:       symbol,
		Timestamp:    time.Now(),
	}

	// Extract price fields from MDEntry groups. In a real FIX parser, we
	// would iterate over the repeating group (tag 268 = NoMDEntries). Here
	// we demonstrate the extraction pattern.
	for _, f := range msg.Fields {
		switch f.Tag {
		case TagMDEntryPx:
			if px, err := strconv.ParseFloat(f.Value, 64); err == nil {
				// Determine if bid or offer based on preceding MDEntryType.
				tick.LastPrice = &px
			}
		case TagMDEntrySz:
			if sz, err := strconv.ParseFloat(f.Value, 64); err == nil {
				tick.LastSize = &sz
			}
		}
	}

	// Non-blocking send.
	select {
	case s.tickCh <- tick:
	default:
		s.logger.Printf("[fix-session] tick channel full, dropping %s", symbol)
	}
}

// handleExecutionReport logs execution report details. In production, this
// would update the order state and notify the trading adapter.
func (s *FIXSession) handleExecutionReport(msg *FIXMessage) {
	s.logger.Printf("[fix-session] execution report: orderID=%s clOrdID=%s execType=%s ordStatus=%s symbol=%s cumQty=%s avgPx=%s",
		msg.GetField(TagOrderID),
		msg.GetField(TagClOrdID),
		msg.GetField(TagExecType),
		msg.GetField(TagOrdStatus),
		msg.GetField(TagSymbol),
		msg.GetField(TagCumQty),
		msg.GetField(TagAvgPx),
	)
}

// ---------------------------------------------------------------------------
// FIXBaseAdapter
// ---------------------------------------------------------------------------

// FIXBaseAdapter provides common FIX protocol functionality that exchange-
// specific adapters (CME, ICE, CBOE) embed and extend. It implements the
// core methods of the ExchangeAdapter and TradingAdapter interfaces, with
// the expectation that concrete adapters override or augment behaviour where
// needed.
type FIXBaseAdapter struct {
	session     *FIXSession
	exchange    string
	out         chan<- adapter.MarketTick
	subs        map[string]bool
	subsMu      sync.Mutex
	instruments []adapter.Instrument
	instMu      sync.RWMutex
	mdReqID     atomic.Int64
	logger      *log.Logger

	// cancelFn stops the tick-forwarding goroutine.
	cancelFn context.CancelFunc
}

// NewFIXBaseAdapter creates a new base adapter for the given exchange name
// and FIX configuration.
func NewFIXBaseAdapter(exchange string, config FIXConfig) *FIXBaseAdapter {
	session := NewFIXSession(config)
	a := &FIXBaseAdapter{
		session:  session,
		exchange: exchange,
		subs:     make(map[string]bool),
		logger:   log.Default(),
	}
	// Set the exchange name on outgoing ticks.
	session.onLogon = func() {
		a.logger.Printf("[%s] FIX session logged on", exchange)
	}
	session.onLogout = func() {
		a.logger.Printf("[%s] FIX session logged out", exchange)
	}
	return a
}

// Session returns the underlying FIX session for exchange-specific adapters
// that need direct access.
func (a *FIXBaseAdapter) Session() *FIXSession {
	return a.session
}

// Name returns the exchange identifier.
func (a *FIXBaseAdapter) Name() string {
	return a.exchange
}

// Connect establishes the FIX session with the exchange.
func (a *FIXBaseAdapter) Connect(ctx context.Context) error {
	a.logger.Printf("[%s] initiating FIX connection", a.exchange)
	if err := a.session.Connect(ctx); err != nil {
		return fmt.Errorf("%s connect: %w", a.exchange, err)
	}
	a.logger.Printf("[%s] FIX connection established", a.exchange)
	return nil
}

// Disconnect tears down the FIX session.
func (a *FIXBaseAdapter) Disconnect(ctx context.Context) error {
	a.logger.Printf("[%s] disconnecting FIX session", a.exchange)

	// Stop the tick-forwarding goroutine if running.
	if a.cancelFn != nil {
		a.cancelFn()
	}

	if err := a.session.Disconnect(ctx); err != nil {
		return fmt.Errorf("%s disconnect: %w", a.exchange, err)
	}
	a.logger.Printf("[%s] FIX session disconnected", a.exchange)
	return nil
}

// SubscribeMarketData sends a FIX Market Data Request (35=V) to subscribe to
// the given symbols and begins forwarding ticks to the output channel.
func (a *FIXBaseAdapter) SubscribeMarketData(ctx context.Context, symbols []string, out chan<- adapter.MarketTick) error {
	a.out = out

	a.subsMu.Lock()
	for _, s := range symbols {
		a.subs[s] = true
	}
	a.subsMu.Unlock()

	// Generate a unique request ID.
	reqID := fmt.Sprintf("MD-%s-%d", a.exchange, a.mdReqID.Add(1))

	// Subscribe to best bid, best offer, and last trade.
	mdEntryTypes := []string{"0", "1", "2"} // Bid, Offer, Trade
	mdReq := NewMarketDataRequestMessage(
		a.session.Config(), a.session.NextSeqNum(),
		reqID, symbols, 1, mdEntryTypes, 1,
	)

	if err := a.session.SendMessage(mdReq); err != nil {
		return fmt.Errorf("%s subscribe: %w", a.exchange, err)
	}

	// Start the tick-forwarding goroutine that reads from the session's tick
	// channel and writes to the caller's output channel. This goroutine runs
	// until the adapter is disconnected.
	if a.cancelFn == nil {
		fwdCtx, cancel := context.WithCancel(ctx)
		a.cancelFn = cancel
		go a.forwardTicks(fwdCtx)
	}

	a.logger.Printf("[%s] subscribed to %d symbols: %v", a.exchange, len(symbols), symbols)
	return nil
}

// UnsubscribeMarketData sends a FIX Market Data Request with unsubscribe type
// for the given symbols.
func (a *FIXBaseAdapter) UnsubscribeMarketData(_ context.Context, symbols []string) error {
	a.subsMu.Lock()
	for _, s := range symbols {
		delete(a.subs, s)
	}
	a.subsMu.Unlock()

	reqID := fmt.Sprintf("MDU-%s-%d", a.exchange, a.mdReqID.Add(1))
	mdReq := NewMarketDataRequestMessage(
		a.session.Config(), a.session.NextSeqNum(),
		reqID, symbols, 2, []string{"0", "1", "2"}, 1,
	)

	if err := a.session.SendMessage(mdReq); err != nil {
		return fmt.Errorf("%s unsubscribe: %w", a.exchange, err)
	}

	a.logger.Printf("[%s] unsubscribed from %d symbols: %v", a.exchange, len(symbols), symbols)
	return nil
}

// PlaceOrder sends a FIX New Order Single (35=D) to the exchange. The base
// implementation constructs the FIX message; concrete adapters may override
// to add exchange-specific fields.
func (a *FIXBaseAdapter) PlaceOrder(_ context.Context, req adapter.PlaceOrderRequest) (*adapter.Order, error) {
	if !a.session.IsConnected() {
		return nil, fmt.Errorf("%s: FIX session not connected", a.exchange)
	}

	nos := NewNewOrderSingleMessage(a.session.Config(), a.session.NextSeqNum(), req)

	// Set the exchange.
	nos.SetField(TagSecurityExchange, a.exchange)

	if err := a.session.SendMessage(nos); err != nil {
		return nil, fmt.Errorf("%s place order: %w", a.exchange, err)
	}

	// In production, we would wait for the Execution Report (35=8) from the
	// exchange to get the assigned OrderID and initial status. For the
	// skeleton, we return a pending order with a synthetic ID.
	clOrdID := req.ClientOrderID
	if clOrdID == "" {
		clOrdID = nos.GetField(TagClOrdID)
	}

	order := &adapter.Order{
		OrderID:       fmt.Sprintf("%s-PENDING-%d", a.exchange, time.Now().UnixNano()),
		ClientOrderID: clOrdID,
		InstrumentID:  req.InstrumentID,
		Symbol:        req.Symbol,
		Exchange:      a.exchange,
		Direction:     req.Direction,
		OrderType:     req.OrderType,
		Price:         req.Price,
		Quantity:      req.Quantity,
		FilledQty:     0,
		Status:        "open",
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	a.logger.Printf("[%s] order submitted: clOrdID=%s symbol=%s %s %s qty=%.4f price=%.4f",
		a.exchange, clOrdID, req.Symbol, req.Direction, req.OrderType, req.Quantity, req.Price)

	return order, nil
}

// CancelOrder sends a FIX Order Cancel Request (35=F) to the exchange.
func (a *FIXBaseAdapter) CancelOrder(_ context.Context, orderID string) error {
	if !a.session.IsConnected() {
		return fmt.Errorf("%s: FIX session not connected", a.exchange)
	}

	cancelClOrdID := fmt.Sprintf("CXL-%d", time.Now().UnixNano())
	cancel := NewOrderCancelRequestMessage(
		a.session.Config(), a.session.NextSeqNum(),
		orderID, cancelClOrdID, "",
	)

	if err := a.session.SendMessage(cancel); err != nil {
		return fmt.Errorf("%s cancel order: %w", a.exchange, err)
	}

	a.logger.Printf("[%s] cancel request sent: origOrderID=%s cancelClOrdID=%s",
		a.exchange, orderID, cancelClOrdID)
	return nil
}

// GetOrder retrieves an order by ID. In a FIX-based workflow, order state is
// typically maintained locally from Execution Reports rather than queried on
// demand. This base implementation returns an error indicating that the order
// store is not yet implemented.
func (a *FIXBaseAdapter) GetOrder(_ context.Context, orderID string) (*adapter.Order, error) {
	a.logger.Printf("[%s] GetOrder called for %s -- local order store not yet implemented", a.exchange, orderID)
	return nil, fmt.Errorf("%s: GetOrder not yet implemented (order state is tracked via execution reports in FIX)", a.exchange)
}

// GetOpenOrders returns open orders. See GetOrder for implementation notes.
func (a *FIXBaseAdapter) GetOpenOrders(_ context.Context, instrumentID string) ([]adapter.Order, error) {
	a.logger.Printf("[%s] GetOpenOrders called for instrument %s -- local order store not yet implemented", a.exchange, instrumentID)
	return nil, fmt.Errorf("%s: GetOpenOrders not yet implemented (order state is tracked via execution reports in FIX)", a.exchange)
}

// GetFills returns recent fills. In a FIX-based workflow, fills arrive as
// Execution Reports (ExecType=Trade) and are stored locally.
func (a *FIXBaseAdapter) GetFills(_ context.Context, instrumentID string, limit int) ([]adapter.Fill, error) {
	a.logger.Printf("[%s] GetFills called for instrument %s (limit %d) -- local fill store not yet implemented", a.exchange, instrumentID, limit)
	return nil, fmt.Errorf("%s: GetFills not yet implemented (fills are tracked via execution reports in FIX)", a.exchange)
}

// GetPositions returns current positions. Position tracking in FIX is
// typically derived from fill accumulation rather than queried directly.
func (a *FIXBaseAdapter) GetPositions(_ context.Context) ([]adapter.ExchangePosition, error) {
	a.logger.Printf("[%s] GetPositions called -- local position tracking not yet implemented", a.exchange)
	return nil, fmt.Errorf("%s: GetPositions not yet implemented (positions are derived from fills in FIX)", a.exchange)
}

// Instruments returns the currently known instruments for this exchange.
// Concrete adapters populate this list during Connect or via Security
// Definition Requests.
func (a *FIXBaseAdapter) Instruments(_ context.Context, _ string) ([]adapter.Instrument, error) {
	a.instMu.RLock()
	defer a.instMu.RUnlock()
	out := make([]adapter.Instrument, len(a.instruments))
	copy(out, a.instruments)
	return out, nil
}

// SetInstruments allows concrete adapters to populate the instrument list.
func (a *FIXBaseAdapter) SetInstruments(instruments []adapter.Instrument) {
	a.instMu.Lock()
	defer a.instMu.Unlock()
	a.instruments = instruments
}

// forwardTicks reads ticks from the FIX session's tick channel and forwards
// them to the subscriber's output channel, setting the exchange name on each
// tick.
func (a *FIXBaseAdapter) forwardTicks(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case tick, ok := <-a.session.tickCh:
			if !ok {
				return
			}
			tick.Exchange = a.exchange
			if a.out != nil {
				select {
				case a.out <- tick:
				default:
					a.logger.Printf("[%s] output channel full, dropping tick for %s", a.exchange, tick.Symbol)
				}
			}
		}
	}
}

// ptrF64 is a helper that returns a pointer to a float64 value.
func ptrF64(v float64) *float64 {
	return &v
}
