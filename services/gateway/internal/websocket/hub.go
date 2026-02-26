package websocket

import (
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
)

// Supported subscription channels.
const (
	ChannelTrades     = "trades"
	ChannelPositions  = "positions"
	ChannelRiskGreeks = "risk.greeks"
	ChannelRiskPnL    = "risk.pnl"
	ChannelRiskVaR    = "risk.var"
	ChannelMarketData = "marketdata"
	ChannelRecon      = "recon"
)

// validChannels is the set of channels clients may subscribe to.
var validChannels = map[string]bool{
	ChannelTrades:     true,
	ChannelPositions:  true,
	ChannelRiskGreeks: true,
	ChannelRiskPnL:    true,
	ChannelRiskVaR:    true,
	ChannelMarketData: true,
	ChannelRecon:      true,
}

// IsValidChannel checks whether a channel name is supported.
func IsValidChannel(ch string) bool {
	return validChannels[ch]
}

// Message is the envelope used for WebSocket communication.
type Message struct {
	Type    string `json:"type"`
	Channel string `json:"channel,omitempty"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		// In production, this should validate the origin.
		return true
	},
}

// Hub manages all active WebSocket clients and broadcasts messages
// to clients subscribed to specific channels.
type Hub struct {
	mu        sync.RWMutex
	clients   map[*Client]bool
	logger    *slog.Logger
	jwtSecret string
}

// NewHub creates a new WebSocket Hub.
func NewHub(logger *slog.Logger, jwtSecret string) *Hub {
	return &Hub{
		clients:   make(map[*Client]bool),
		logger:    logger,
		jwtSecret: jwtSecret,
	}
}

// Register adds a client to the hub.
func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
	h.logger.Info("websocket client connected",
		slog.String("user_id", c.userID),
		slog.String("remote_addr", c.conn.RemoteAddr().String()),
	)
}

// Unregister removes a client from the hub and closes its send channel.
func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
	h.mu.Unlock()
	h.logger.Info("websocket client disconnected",
		slog.String("user_id", c.userID),
	)
}

// Broadcast sends a message to all clients subscribed to the given channel.
func (h *Hub) Broadcast(channel string, data any) {
	msg := Message{
		Type:    "broadcast",
		Channel: channel,
		Data:    data,
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.IsSubscribed(channel) {
			select {
			case client.send <- msg:
			default:
				// Client send buffer is full; drop the message.
				h.logger.Warn("dropping message for slow client",
					slog.String("user_id", client.userID),
					slog.String("channel", channel),
				)
			}
		}
	}
}

// Publish sends a pre-built Message to all clients subscribed to msg.Channel.
// Unlike Broadcast, this gives the caller full control over the message envelope.
func (h *Hub) Publish(msg Message) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.IsSubscribed(msg.Channel) {
			select {
			case client.send <- msg:
			default:
				h.logger.Warn("dropping message for slow client",
					slog.String("user_id", client.userID),
					slog.String("channel", msg.Channel),
				)
			}
		}
	}
}

// ClientCount returns the number of connected clients.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// HandleWebSocket upgrades an HTTP connection to WebSocket and registers
// the client. It authenticates via a token query parameter or the
// Authorization header.
func (h *Hub) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Authenticate the WebSocket connection.
	userID, role, err := h.authenticate(r)
	if err != nil {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Error("websocket upgrade failed", slog.String("error", err.Error()))
		return
	}

	client := NewClient(h, conn, userID, role)
	h.Register(client)

	// Start read and write pumps in separate goroutines.
	go client.writePump()
	go client.readPump()
}

// authenticate extracts and validates a JWT from the request.
// It checks the "token" query parameter first, then the Authorization header.
func (h *Hub) authenticate(r *http.Request) (userID string, role string, err error) {
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		authHeader := r.Header.Get("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr = strings.TrimPrefix(authHeader, "Bearer ")
		}
	}

	if tokenStr == "" {
		return "", "", jwt.ErrSignatureInvalid
	}

	token, err := jwt.Parse(tokenStr, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(h.jwtSecret), nil
	})
	if err != nil || !token.Valid {
		return "", "", jwt.ErrSignatureInvalid
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", "", jwt.ErrSignatureInvalid
	}

	userID, _ = claims["user_id"].(string)
	if userID == "" {
		userID, _ = claims["sub"].(string)
	}
	role, _ = claims["role"].(string)

	return userID, role, nil
}
