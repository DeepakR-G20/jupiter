package websocket

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// Time allowed to write a message to the peer.
	writeWait = 10 * time.Second

	// Time allowed to read the next pong message from the peer.
	pongWait = 60 * time.Second

	// Send pings to peer with this period. Must be less than pongWait.
	pingPeriod = (pongWait * 9) / 10

	// Maximum message size allowed from peer.
	maxMessageSize = 4096

	// Maximum number of messages buffered in the send channel.
	sendBufferSize = 256
)

// clientMessage is the envelope for messages received from WebSocket clients.
type clientMessage struct {
	Action  string `json:"action"`
	Channel string `json:"channel,omitempty"`
}

// Client represents a single WebSocket connection.
type Client struct {
	hub    *Hub
	conn   *websocket.Conn
	send   chan Message
	userID string
	role   string

	mu            sync.RWMutex
	subscriptions map[string]bool
}

// NewClient creates a new WebSocket client.
func NewClient(hub *Hub, conn *websocket.Conn, userID, role string) *Client {
	return &Client{
		hub:           hub,
		conn:          conn,
		send:          make(chan Message, sendBufferSize),
		userID:        userID,
		role:          role,
		subscriptions: make(map[string]bool),
	}
}

// IsSubscribed checks if the client is subscribed to the given channel.
func (c *Client) IsSubscribed(channel string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.subscriptions[channel]
}

// Subscribe adds a channel subscription for this client.
func (c *Client) Subscribe(channel string) {
	c.mu.Lock()
	c.subscriptions[channel] = true
	c.mu.Unlock()
}

// Unsubscribe removes a channel subscription for this client.
func (c *Client) Unsubscribe(channel string) {
	c.mu.Lock()
	delete(c.subscriptions, channel)
	c.mu.Unlock()
}

// readPump reads messages from the WebSocket connection.
// It handles subscribe/unsubscribe actions and responds accordingly.
func (c *Client) readPump() {
	defer func() {
		c.hub.Unregister(c)
		c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err,
				websocket.CloseGoingAway,
				websocket.CloseNormalClosure,
			) {
				c.hub.logger.Warn("websocket read error",
					slog.String("error", err.Error()),
					slog.String("user_id", c.userID),
				)
			}
			return
		}

		var msg clientMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			c.sendError("invalid message format")
			continue
		}

		switch msg.Action {
		case "subscribe":
			c.handleSubscribe(msg.Channel)
		case "unsubscribe":
			c.handleUnsubscribe(msg.Channel)
		case "ping":
			c.sendMessage(Message{Type: "pong"})
		default:
			c.sendError("unknown action: " + msg.Action)
		}
	}
}

// writePump writes messages from the send channel to the WebSocket connection.
// It also sends periodic pings to keep the connection alive.
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub closed the channel.
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			if err := c.conn.WriteJSON(msg); err != nil {
				c.hub.logger.Warn("websocket write error",
					slog.String("error", err.Error()),
					slog.String("user_id", c.userID),
				)
				return
			}

		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// handleSubscribe processes a subscribe action from the client.
func (c *Client) handleSubscribe(channel string) {
	if channel == "" {
		c.sendError("channel is required for subscribe")
		return
	}

	if !IsValidChannel(channel) {
		c.sendError("unknown channel: " + channel)
		return
	}

	c.Subscribe(channel)
	c.hub.logger.Info("client subscribed",
		slog.String("user_id", c.userID),
		slog.String("channel", channel),
	)

	c.sendMessage(Message{
		Type:    "subscribed",
		Channel: channel,
	})
}

// handleUnsubscribe processes an unsubscribe action from the client.
func (c *Client) handleUnsubscribe(channel string) {
	if channel == "" {
		c.sendError("channel is required for unsubscribe")
		return
	}

	c.Unsubscribe(channel)
	c.hub.logger.Info("client unsubscribed",
		slog.String("user_id", c.userID),
		slog.String("channel", channel),
	)

	c.sendMessage(Message{
		Type:    "unsubscribed",
		Channel: channel,
	})
}

// sendMessage sends a message to the client's send channel.
func (c *Client) sendMessage(msg Message) {
	select {
	case c.send <- msg:
	default:
		// Buffer full; message dropped.
	}
}

// sendError sends an error message to the client.
func (c *Client) sendError(errMsg string) {
	c.sendMessage(Message{
		Type:  "error",
		Error: errMsg,
	})
}
