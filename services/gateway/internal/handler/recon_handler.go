package handler

import (
	"log/slog"
	"net/http"
)

// ReconHandler proxies REST calls to the Reconciliation Service.
type ReconHandler struct {
	reconServiceURL string
	httpClient      *http.Client
	logger          *slog.Logger
}

// NewReconHandler creates a new ReconHandler that forwards requests to the given
// Reconciliation Service base URL.
func NewReconHandler(reconServiceURL string, logger *slog.Logger) *ReconHandler {
	return &ReconHandler{
		reconServiceURL: reconServiceURL,
		httpClient:      defaultProxyClient(),
		logger:          logger,
	}
}

// RunRecon handles POST /api/v1/recon/run.
// Triggers a reconciliation run for a specific exchange.
func (h *ReconHandler) RunRecon(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.reconServiceURL, h.httpClient, h.logger)
}

// GetBreaks handles GET /api/v1/recon/breaks.
// Lists reconciliation breaks, optionally filtered by status and exchange.
func (h *ReconHandler) GetBreaks(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.reconServiceURL, h.httpClient, h.logger)
}

// GetBreak handles GET /api/v1/recon/breaks/{breakId}.
// Retrieves a single break by ID.
func (h *ReconHandler) GetBreak(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.reconServiceURL, h.httpClient, h.logger)
}

// ResolveBreak handles POST /api/v1/recon/breaks/{breakId}/resolve.
// Resolves a reconciliation break with a resolution note.
func (h *ReconHandler) ResolveBreak(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.reconServiceURL, h.httpClient, h.logger)
}

// GetReconStatus handles GET /api/v1/recon/status.
// Returns overall reconciliation status across all exchanges.
func (h *ReconHandler) GetReconStatus(w http.ResponseWriter, r *http.Request) {
	proxyRequest(w, r, h.reconServiceURL, h.httpClient, h.logger)
}
