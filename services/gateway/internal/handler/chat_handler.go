package handler

import (
	"log/slog"
	"net/http"
)

// ChatHandler proxies REST calls to the Chat Pricing FastAPI backend.
type ChatHandler struct {
	chatPricingURL string
	httpClient     *http.Client
	logger         *slog.Logger
}

// NewChatHandler creates a new ChatHandler that forwards requests to the given
// Chat Pricing base URL.
func NewChatHandler(chatPricingURL string, logger *slog.Logger) *ChatHandler {
	return &ChatHandler{
		chatPricingURL: chatPricingURL,
		httpClient:     defaultProxyClient(),
		logger:         logger,
	}
}

// ParseAndPrice handles POST /api/v1/chat/price.
// Sends a natural-language pricing request to the Chat Pricing service, which
// parses the input and returns a structured price.
func (h *ChatHandler) ParseAndPrice(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.chatPricingURL, h.httpClient, h.logger)
}

// ParseOnly handles POST /api/v1/chat/parse.
// Parses a natural-language trade description without pricing it.
func (h *ChatHandler) ParseOnly(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.chatPricingURL, h.httpClient, h.logger)
}

// GetSession handles GET /api/v1/chat/sessions/{sessionId}.
// Retrieves a chat pricing session by ID.
func (h *ChatHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.chatPricingURL, h.httpClient, h.logger)
}
