package handler

import (
	"log/slog"
	"net/http"
)

// RiskHandler proxies REST calls to the Risk Engine FastAPI backend.
type RiskHandler struct {
	riskEngineURL string
	httpClient    *http.Client
	logger        *slog.Logger
}

// NewRiskHandler creates a new RiskHandler that forwards requests to the given
// Risk Engine base URL.
func NewRiskHandler(riskEngineURL string, logger *slog.Logger) *RiskHandler {
	return &RiskHandler{
		riskEngineURL: riskEngineURL,
		httpClient:    defaultProxyClient(),
		logger:        logger,
	}
}

// PriceInstrument handles POST /api/v1/risk/price.
// Proxies the pricing request to the Risk Engine.
func (h *RiskHandler) PriceInstrument(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.riskEngineURL, h.httpClient, h.logger)
}

// GetGreeks handles GET /api/v1/risk/greeks/{bookId}.
// Retrieves computed Greeks for positions in the specified book.
func (h *RiskHandler) GetGreeks(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.riskEngineURL, h.httpClient, h.logger)
}

// GetPnL handles GET /api/v1/risk/pnl/{bookId}.
// Retrieves profit-and-loss breakdown for the specified book.
func (h *RiskHandler) GetPnL(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.riskEngineURL, h.httpClient, h.logger)
}

// ListModels handles GET /api/v1/risk/models.
// Lists available pricing models registered in the Risk Engine.
func (h *RiskHandler) ListModels(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.riskEngineURL, h.httpClient, h.logger)
}

// ReloadModels handles POST /api/v1/risk/models/reload.
// Triggers a hot-reload of pricing models. Admin only.
func (h *RiskHandler) ReloadModels(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.riskEngineURL, h.httpClient, h.logger)
}

// RunStressTest handles POST /api/v1/risk/stress.
// Runs a stress-test scenario against the Risk Engine.
func (h *RiskHandler) RunStressTest(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.riskEngineURL, h.httpClient, h.logger)
}
