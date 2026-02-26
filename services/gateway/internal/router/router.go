package router

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jupiter-trading/jupiter/services/gateway/internal/handler"
	"github.com/jupiter-trading/jupiter/services/gateway/internal/middleware"
	"github.com/jupiter-trading/jupiter/services/gateway/internal/websocket"
)

// AuthEndpoints is the interface for auth-related HTTP handlers.
type AuthEndpoints interface {
	Login(w http.ResponseWriter, r *http.Request)
	Refresh(w http.ResponseWriter, r *http.Request)
	Me(w http.ResponseWriter, r *http.Request)
}

// TradeEndpoints is the interface for trade-related HTTP handlers.
type TradeEndpoints interface {
	CreateTrade(w http.ResponseWriter, r *http.Request)
	ListTrades(w http.ResponseWriter, r *http.Request)
	GetTrade(w http.ResponseWriter, r *http.Request)
	AmendTrade(w http.ResponseWriter, r *http.Request)
	CancelTrade(w http.ResponseWriter, r *http.Request)
	GetTradeEvents(w http.ResponseWriter, r *http.Request)
}

// InstrumentEndpoints is the interface for instrument-related HTTP handlers.
type InstrumentEndpoints interface {
	ListInstruments(w http.ResponseWriter, r *http.Request)
	GetInstrument(w http.ResponseWriter, r *http.Request)
	CreateInstrument(w http.ResponseWriter, r *http.Request)
}

// BookEndpoints is the interface for book-related HTTP handlers.
type BookEndpoints interface {
	ListBooks(w http.ResponseWriter, r *http.Request)
	GetBook(w http.ResponseWriter, r *http.Request)
	CreateBook(w http.ResponseWriter, r *http.Request)
}

// RiskGreeksEndpoints computes Greeks from booked trades in the DB.
type RiskGreeksEndpoints interface {
	GetGreeks(w http.ResponseWriter, r *http.Request)
	GetPnL(w http.ResponseWriter, r *http.Request)
	RiskSlide(w http.ResponseWriter, r *http.Request)
}

// Config holds the dependencies needed to build the router.
type Config struct {
	Logger            *slog.Logger
	JWTSecret         string
	CORSOrigins       []string
	RateLimitPerSec   int
	HealthHandler     *handler.HealthHandler
	AuthHandler       AuthEndpoints
	TradeHandler      TradeEndpoints
	InstrumentHandler InstrumentEndpoints
	BookHandler       BookEndpoints
	RiskHandler       *handler.RiskHandler
	RiskGreeksHandler RiskGreeksEndpoints // DB-backed greeks computation
	ChatHandler       *handler.ChatHandler
	PositionHandler   *handler.PositionHandler
	ReconHandler      *handler.ReconHandler
	WSHub             *websocket.Hub // nil = no WebSocket support
}

// New creates and configures the chi router with all routes and middleware.
func New(cfg Config) http.Handler {
	r := chi.NewRouter()

	// Global middleware applied to all routes.
	r.Use(middleware.CORS(cfg.CORSOrigins))
	r.Use(middleware.PrometheusMetrics())
	r.Use(middleware.Logging(cfg.Logger))
	r.Use(middleware.NewRateLimiter(cfg.RateLimitPerSec).Handler())

	// Public routes (no auth required).
	r.Get("/health", cfg.HealthHandler.Health)
	r.Handle("/metrics", handler.MetricsHandler())

	r.Route("/api/v1", func(r chi.Router) {
		// Public auth routes.
		r.Post("/auth/login", cfg.AuthHandler.Login)
		r.Post("/auth/refresh", cfg.AuthHandler.Refresh)

		// Protected routes (require JWT).
		r.Group(func(r chi.Router) {
			r.Use(middleware.JWTAuth(cfg.JWTSecret))

			// Auth - current user.
			r.Get("/auth/me", cfg.AuthHandler.Me)

			// Trades.
			r.Post("/trades", cfg.TradeHandler.CreateTrade)
			r.Get("/trades", cfg.TradeHandler.ListTrades)
			r.Get("/trades/{id}", cfg.TradeHandler.GetTrade)
			r.Put("/trades/{id}", cfg.TradeHandler.AmendTrade)
			r.Delete("/trades/{id}", cfg.TradeHandler.CancelTrade)
			r.Post("/trades/{id}/cancel", cfg.TradeHandler.CancelTrade)
			r.Get("/trades/{id}/events", cfg.TradeHandler.GetTradeEvents)

			// Instruments.
			r.Get("/instruments", cfg.InstrumentHandler.ListInstruments)
			r.Get("/instruments/{id}", cfg.InstrumentHandler.GetInstrument)

			// Instrument creation requires admin role.
			r.With(middleware.RequireRole("USER_ROLE_ADMIN", "admin")).
				Post("/instruments", cfg.InstrumentHandler.CreateInstrument)

			// Books.
			r.Get("/books", cfg.BookHandler.ListBooks)
			r.Post("/books", cfg.BookHandler.CreateBook)
			r.Get("/books/{id}", cfg.BookHandler.GetBook)

			// Risk endpoints: greeks/pnl computed from DB; price/models proxied to risk engine.
			r.Post("/risk/price", cfg.RiskHandler.PriceInstrument)
			r.Get("/risk/greeks/{bookId}", cfg.RiskGreeksHandler.GetGreeks)
			r.Get("/risk/pnl/{bookId}", cfg.RiskGreeksHandler.GetPnL)
			r.Post("/risk/slide", cfg.RiskGreeksHandler.RiskSlide)
			r.Get("/risk/models", cfg.RiskHandler.ListModels)
			r.With(middleware.RequireRole("USER_ROLE_ADMIN", "admin")).
				Post("/risk/models/reload", cfg.RiskHandler.ReloadModels)
			r.Post("/risk/stress", cfg.RiskHandler.RunStressTest)

			// Chat Pricing proxy endpoints.
			r.Post("/chat/price", cfg.ChatHandler.ParseAndPrice)
			r.Post("/chat/parse", cfg.ChatHandler.ParseOnly)
			r.Get("/chat/sessions/{sessionId}", cfg.ChatHandler.GetSession)

			// Position endpoints (direct PostgreSQL reads).
			r.Get("/positions", cfg.PositionHandler.ListPositions)
			r.Get("/positions/summary", cfg.PositionHandler.GetSummary)
			r.Get("/positions/{bookId}", cfg.PositionHandler.GetBookPositions)

			// Reconciliation proxy endpoints.
			r.Post("/recon/run", cfg.ReconHandler.RunRecon)
			r.Get("/recon/breaks", cfg.ReconHandler.GetBreaks)
			r.Get("/recon/breaks/{breakId}", cfg.ReconHandler.GetBreak)
			r.Post("/recon/breaks/{breakId}/resolve", cfg.ReconHandler.ResolveBreak)
			r.Get("/recon/status", cfg.ReconHandler.GetReconStatus)
		})
	})

	// WebSocket endpoint (requires JWT via query param or header).
	if cfg.WSHub != nil {
		r.Get("/ws", func(w http.ResponseWriter, r *http.Request) {
			cfg.WSHub.HandleWebSocket(w, r)
		})
	}

	return r
}
