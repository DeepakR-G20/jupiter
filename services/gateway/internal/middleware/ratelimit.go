package middleware

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// tokenBucket implements a simple token bucket rate limiter.
type tokenBucket struct {
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time
}

func newTokenBucket(rate int) *tokenBucket {
	return &tokenBucket{
		tokens:     float64(rate),
		maxTokens:  float64(rate),
		refillRate: float64(rate),
		lastRefill: time.Now(),
	}
}

// allow checks whether a single request is permitted and consumes a token if so.
func (tb *tokenBucket) allow() bool {
	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	tb.tokens += elapsed * tb.refillRate
	if tb.tokens > tb.maxTokens {
		tb.tokens = tb.maxTokens
	}
	tb.lastRefill = now

	if tb.tokens < 1 {
		return false
	}
	tb.tokens--
	return true
}

// RateLimiter is an in-memory per-IP rate limiter using token buckets.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	rate    int
	// cleanup tracking
	lastCleanup time.Time
}

// NewRateLimiter creates a rate limiter allowing the given number of requests
// per second per IP address.
func NewRateLimiter(ratePerSecond int) *RateLimiter {
	return &RateLimiter{
		buckets:     make(map[string]*tokenBucket),
		rate:        ratePerSecond,
		lastCleanup: time.Now(),
	}
}

// Handler returns middleware that rate-limits requests by client IP.
func (rl *RateLimiter) Handler() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := extractIP(r)

			rl.mu.Lock()
			// Periodic cleanup of stale entries (every 60 seconds).
			if time.Since(rl.lastCleanup) > 60*time.Second {
				rl.cleanup()
				rl.lastCleanup = time.Now()
			}

			bucket, exists := rl.buckets[ip]
			if !exists {
				bucket = newTokenBucket(rl.rate)
				rl.buckets[ip] = bucket
			}

			allowed := bucket.allow()
			rl.mu.Unlock()

			if !allowed {
				w.Header().Set("Retry-After", "1")
				http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// cleanup removes token buckets that have been idle for more than 5 minutes.
func (rl *RateLimiter) cleanup() {
	cutoff := time.Now().Add(-5 * time.Minute)
	for ip, bucket := range rl.buckets {
		if bucket.lastRefill.Before(cutoff) {
			delete(rl.buckets, ip)
		}
	}
}

// extractIP gets the client IP from the request, checking X-Forwarded-For
// and X-Real-IP headers before falling back to RemoteAddr.
func extractIP(r *http.Request) string {
	// Check X-Forwarded-For first (may contain multiple IPs).
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take the first IP in the chain.
		for i := 0; i < len(xff); i++ {
			if xff[i] == ',' {
				return xff[:i]
			}
		}
		return xff
	}

	// Check X-Real-IP.
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}

	// Fall back to RemoteAddr.
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}
