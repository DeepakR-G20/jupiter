package handler

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// defaultProxyClient returns an HTTP client configured for backend proxying.
func defaultProxyClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 20,
			IdleConnTimeout:     90 * time.Second,
		},
	}
}

// proxyRequest forwards an HTTP request to a backend service and copies the
// response back to the caller. It preserves the request method, path, query
// string, headers, and body.
func proxyRequest(w http.ResponseWriter, r *http.Request, targetBaseURL string, client *http.Client, logger *slog.Logger) {
	// Build the target URL by combining the base URL with the original
	// request path and query string.
	targetURL := strings.TrimRight(targetBaseURL, "/") + r.URL.Path
	if r.URL.RawQuery != "" {
		targetURL += "?" + r.URL.RawQuery
	}

	// Create the outbound request with the same method and body.
	proxyReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, r.Body)
	if err != nil {
		logger.Error("failed to create proxy request",
			slog.String("target", targetURL),
			slog.String("error", err.Error()),
		)
		writeError(w, http.StatusInternalServerError, "failed to create proxy request")
		return
	}

	// Copy relevant headers from the inbound request.
	for _, header := range []string{"Content-Type", "Accept", "Authorization", "X-Request-ID"} {
		if v := r.Header.Get(header); v != "" {
			proxyReq.Header.Set(header, v)
		}
	}

	// Execute the request against the backend service.
	resp, err := client.Do(proxyReq)
	if err != nil {
		logger.Error("proxy request failed",
			slog.String("target", targetURL),
			slog.String("error", err.Error()),
		)
		writeError(w, http.StatusBadGateway, fmt.Sprintf("backend service unavailable: %s", err.Error()))
		return
	}
	defer resp.Body.Close()

	// Copy response headers from the backend to the client.
	for key, values := range resp.Header {
		for _, v := range values {
			w.Header().Add(key, v)
		}
	}

	// Write the backend status code and body back to the client.
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, resp.Body); err != nil {
		logger.Error("failed to copy proxy response body",
			slog.String("target", targetURL),
			slog.String("error", err.Error()),
		)
	}
}
