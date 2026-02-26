# Jupiter Technical Overview

## Table of Contents

1. [What is Jupiter](#1-what-is-jupiter)
2. [Architecture at a Glance](#2-architecture-at-a-glance)
3. [Technology Choices and Why](#3-technology-choices-and-why)
4. [The Eight Services](#4-the-eight-services)
5. [Data Layer: PostgreSQL, Redis, NATS](#5-data-layer-postgresql-redis-nats)
6. [Event Sourcing: The Core Integrity Model](#6-event-sourcing-the-core-integrity-model)
7. [Security: Authentication, Authorization, SSO](#7-security-authentication-authorization-sso)
8. [The Frontend](#8-the-frontend)
9. [Risk and Pricing](#9-risk-and-pricing)
10. [Infrastructure: Docker, Kubernetes, CI/CD](#10-infrastructure-docker-kubernetes-cicd)
11. [Monitoring and Observability](#11-monitoring-and-observability)
12. [Load Testing](#12-load-testing)
13. [Design Decisions and Trade-offs](#13-design-decisions-and-trade-offs)

---

## 1. What is Jupiter

Jupiter is a trade booking and risk management platform designed for a proprietary derivatives trading firm. It handles the full lifecycle of a trade — from pricing an instrument, to booking the trade, to computing real-time portfolio risk — across multiple asset classes: crypto, equities, FX, rates, and commodities.

Think of it as the internal system a prop trading desk would use to:

- **Price** options and other derivatives using quantitative models (Black-Scholes, SABR, Monte Carlo)
- **Book** trades into organized books (trading, hedge, house)
- **Monitor** real-time portfolio Greeks (delta, gamma, vega, theta) and P&L
- **Analyze** risk through stress tests, spot ladders, and VaR calculations
- **Reconcile** internal positions against exchange positions
- **Stream** live market data from multiple exchanges (Deribit, Binance, CBOE, ICE, CME)

The system is approximately 37,000 lines of code across 296 source files: 86 Go files (~17,000 lines), 46 Python files (~6,800 lines), and 53 TypeScript/React files (~6,200 lines), plus configuration, infrastructure, and protobuf definitions.

---

## 2. Architecture at a Glance

Jupiter follows a **microservices architecture** with 8 backend services, a React frontend, and three infrastructure components.

```
                            ┌─────────────────┐
                            │   React Frontend │
                            │   (Vite + TS)    │
                            │      :3000       │
                            └────────┬────────┘
                                     │ HTTP + WebSocket
                            ┌────────▼────────┐
                            │     Gateway      │
                            │    (Go, :8080)   │
                            │ REST API + WS Hub│
                            └───┬────┬────┬───┘
                 ┌──────────────┘    │    └──────────────┐
                 │                   │                   │
      ┌──────────▼──┐    ┌──────────▼──┐    ┌──────────▼──────┐
      │ Trade Svc   │    │ Risk Engine │    │ Chat Pricing    │
      │ (Go, :9001) │    │ (Py, :9005) │    │ (Py, :9006)     │
      └──────┬──────┘    └─────────────┘    └─────────────────┘
             │
    ┌────────┼────────┬─────────────┬───────────────┐
    │        │        │             │               │
┌───▼──┐ ┌──▼───┐ ┌──▼────┐ ┌─────▼─────┐ ┌──────▼──────┐
│ Auth │ │Market│ │Positn │ │   Recon   │ │ PostgreSQL  │
│:9002 │ │Data  │ │:9004  │ │   :9007   │ │ Redis, NATS │
└──────┘ │:9003 │ └───────┘ └───────────┘ └─────────────┘
         └──────┘
```

All client traffic enters through the **Gateway**, which handles authentication, rate limiting, and routing. The Gateway communicates with backend services via gRPC (in production mode) or directly via PostgreSQL and HTTP (in local development mode).

**NATS JetStream** acts as the event bus — when a trade is booked, the Trade Service publishes an event, and downstream services (Position, Risk, Gateway WebSocket) consume it asynchronously.

---

## 3. Technology Choices and Why

### Go (Gateway, Trade, Auth, Position, MarketData, Recon)

Go was chosen for all network-facing and I/O-heavy services because:

- **Goroutines** make concurrent programming trivial. The Gateway handles thousands of simultaneous WebSocket connections, each as a lightweight goroutine (~4 KB stack). The Risk Slide endpoint fires 55+ concurrent HTTP calls using goroutines with a semaphore for backpressure.
- **Compilation to static binaries** produces tiny Docker images (~30-50 MB) with fast startup. No runtime dependencies, no JVM warm-up, no interpreter overhead.
- **Strong typing and fast compilation** catches errors early. The entire codebase compiles in under 10 seconds.
- **Standard library** covers most needs: HTTP server, JSON encoding, cryptography, testing. External dependencies are minimal (chi router, pgx database driver, NATS client, JWT library).

Go is intentionally *boring* — it has few features, which means less to go wrong in production. For a trading system where reliability matters more than developer ergonomics, this is a feature, not a limitation.

### Python (Risk Engine, Chat Pricing)

Python was chosen for computation-heavy and AI-integrated services because:

- **NumPy and SciPy** provide battle-tested implementations of mathematical functions needed for option pricing (cumulative normal distribution, matrix operations, Monte Carlo simulation).
- **The Anthropic SDK** for Claude API integration in the Chat Pricing service. The Python AI/ML ecosystem is unmatched — trying to do NLP trade parsing in Go would be fighting the tooling.
- **Quant familiarity**: Quantitative analysts write Python. The risk engine's plugin system lets quants drop in a `.py` file implementing the `PricingModel` abstract base class, and the registry auto-discovers it. Asking quants to write Go would slow model development.
- **Pydantic** for data validation ensures pricing inputs are well-typed with clear error messages.

The trade-off: Python services are ~3-5x slower per request than Go equivalents. This is acceptable because pricing calculations are CPU-bound (not I/O-bound), and the risk engine is called relatively infrequently compared to the gateway.

### React + TypeScript + Vite (Frontend)

- **React 18** with hooks and functional components. No class components.
- **TypeScript** for type safety across the ~6,200 lines of frontend code. Every API response has a corresponding TypeScript interface.
- **Vite** for fast development builds (~200ms hot reload) and optimized production bundles.
- **AG Grid** for the trade blotter and position tables. AG Grid handles thousands of rows with virtual scrolling and cell-level update animation — critical for a live trading dashboard.
- **Zustand** for state management instead of Redux. Zustand is ~1 KB, has no boilerplate, and uses a simple `create((set) => ({ ... }))` pattern. For a trading app where state is mostly server-driven (via React Query), a lightweight store is sufficient.
- **TanStack React Query** for server state. All API calls go through React Query with automatic polling (30-second intervals for Greeks/P&L), cache invalidation on mutations, and optimistic updates.
- **Tailwind CSS** for styling. Utility classes produce a consistent dark-themed UI without writing CSS files.

### PostgreSQL 16

- **ACID transactions** are non-negotiable for a trading system. When a trade is booked, the event store write and the trades table write must both succeed or both fail.
- **JSONB columns** store event payloads and diffs, giving us the flexibility of a document store within a relational database.
- **CHECK constraints** enforce business rules at the database level: directions must be 'buy' or 'sell', trade statuses must be valid enum values. These constraints cannot be bypassed by application bugs.
- **Triggers** enforce the append-only property of the event store. Even a DBA with superuser access cannot modify historical trade events — the trigger raises an exception.
- **Mature tooling**: pgx driver for Go, robust backup/restore, streaming replication for HA.

### Redis 7

- **In-memory speed** for market data caching. A tick lookup takes microseconds, not milliseconds.
- **TTL-based expiration**: Market data ticks expire after 5 minutes. If an exchange feed goes stale, the cached data automatically disappears rather than serving stale prices.
- **Simple key-value model**: `md:tick:BTC` → JSON-encoded tick. No complex data modeling needed.
- Redis is purely a cache layer — if it goes down, the system falls back to PostgreSQL. No data is stored exclusively in Redis.

### NATS JetStream

- **Lightweight message broker** with <10 MB memory footprint and sub-millisecond latency. Compared to Kafka (which requires ZooKeeper/KRaft, JVM, significant RAM), NATS is operationally simpler.
- **JetStream** adds persistence and exactly-once semantics on top of core NATS pub/sub. Messages are stored on disk, consumers track their position, and replay is possible.
- **Durable consumers** survive service restarts. The Position Service uses `Durable("position-service")` with `DeliverAll()` — even if it's down for an hour, it processes every missed trade event when it comes back.
- **Subject hierarchies** (`trade.created`, `trade.amended`, `md.crypto.BTC`) allow fine-grained subscriptions. The Gateway subscribes to `trade.>` (all trade events) while the Position Service only cares about specific event types.

The trade-off versus Kafka: NATS lacks Kafka's ecosystem (Connect, Streams, ksqlDB) and throughput at extreme scale (millions of messages/sec). For Jupiter's volume (thousands of trades/day, tens of thousands of ticks/sec), NATS is more than sufficient and dramatically simpler to operate.

---

## 4. The Eight Services

### Gateway (Go, port 8080)

The **single entry point** for all client traffic. Every HTTP request and WebSocket connection goes through the Gateway.

**Responsibilities:**
- REST API routing (chi router with middleware chain)
- JWT authentication and authorization
- Rate limiting (per-IP token bucket)
- CORS enforcement
- WebSocket hub for real-time streaming
- Prometheus metrics collection
- Request logging

**In production mode**: The Gateway is a pure proxy — it forwards requests to backend services via gRPC (using the protobuf service definitions in `proto/`).

**In local development mode**: The Gateway talks directly to PostgreSQL via the `handler/db_*.go` and `handler/direct_*.go` files, which implement the same REST endpoints without needing the gRPC backend services running. This is a pragmatic shortcut that lets a developer run the full system with just: `./bin/gateway`, `python -m risk_engine.main`, and `npm run dev`.

**Key code:**
- `services/gateway/internal/router/router.go` — Route definitions and middleware wiring
- `services/gateway/internal/middleware/` — JWT auth, CORS, rate limiter, Prometheus metrics, logging
- `services/gateway/internal/handler/` — Request handlers (direct DB and proxy modes)
- `services/gateway/internal/websocket/` — WebSocket hub and NATS subscriber

### Trade Service (Go, port 9001)

Owns the trade lifecycle: create, amend, cancel.

**Key design:** Every mutation writes to the append-only `trade_events` table first (the source of truth), then updates the materialized `trades` table, then publishes to NATS asynchronously. The event store write and the trades table write happen in a single PostgreSQL transaction — either both succeed or neither does.

**Key code:**
- `services/trade/internal/service/trade_service.go` — Business logic (CreateTrade, AmendTrade, CancelTrade)
- `services/trade/internal/repository/` — Event store and trade repository (PostgreSQL)
- `services/trade/internal/publisher/nats_publisher.go` — NATS event publishing

### Auth Service (Go, port 9002)

Handles user authentication and management.

**Capabilities:**
- Username/password login with bcrypt password hashing
- JWT issuance (access token: 24h, refresh token: 7d, HS256 signing)
- Token refresh without re-authentication
- User CRUD (create, list, update, deactivate)
- OIDC/SSO integration (Google, Okta, Auth0, Azure AD, Keycloak) with PKCE, JWKS validation, and automatic user provisioning

**Key code:**
- `services/auth/internal/service/auth_service.go` — Login, token generation
- `services/auth/internal/oidc/` — Provider discovery, code exchange, JWKS token validation, role mapping

### Market Data Service (Go, port 9003)

Maintains real-time market data feeds from multiple exchanges.

**Architecture:** A pluggable adapter system where each exchange implements the `ExchangeAdapter` interface:

```go
type ExchangeAdapter interface {
    Name() string
    Connect(ctx context.Context) error
    Disconnect(ctx context.Context) error
    SubscribeMarketData(ctx context.Context, symbols []string, out chan<- MarketTick) error
}
```

**Implemented adapters:**
- **Crypto:** Deribit (options, perpetuals), Binance (spot, futures), OKX, Bybit
- **Traditional:** CBOE (equity options, FIX protocol), ICE (energy/commodity futures, FIX 4.4), CME (rates/equity index futures)

**Data flow:** Exchange WebSocket → Adapter → Normalize → Cache to Redis (`md:tick:BTC`, 5-min TTL) → Publish to NATS (`md.crypto.BTC`) → Gateway WebSocket → Browser.

All ticks are normalized to a common `MarketTick` struct regardless of the source exchange, so downstream consumers don't need to know whether a price came from Deribit or Binance.

### Position Service (Go, port 9004)

Maintains real-time position aggregates by consuming trade events from NATS.

**Event processing:**
- `trade.created` → Add quantity to position (buy = +qty, sell = -qty), update average entry price
- `trade.amended` → Reverse the old trade, apply the new one
- `trade.cancelled` → Reverse the trade direction

The Position Service uses a **durable NATS consumer** with `DeliverAll()` — on startup, it replays every trade event that has ever been published, rebuilding positions from scratch. This means positions are always consistent with the event log, even if the service was down for a period.

### Risk Engine (Python, port 9005)

Stateless pricing and risk computation service.

**Pricing models** are registered via a plugin system:
- **Black-Scholes** — Analytical closed-form solution for European options. Fast (microseconds per price).
- **SABR** — Stochastic Alpha Beta Rho model for implied volatility smile fitting.
- **Monte Carlo** — Geometric Brownian Motion simulation with bump-and-reprice Greeks, configurable paths (default 100,000). Slower but handles path-dependent payoffs.

**Plugin architecture:**
Any `.py` file placed in the plugins directory that defines a class inheriting from `PricingModel` (the abstract base class) is automatically discovered by the registry and made available via the `/api/v1/risk/price` endpoint. The registry supports hot-reload — call `/api/v1/risk/models/reload` to pick up new models without restarting the service.

**Additional capabilities:**
- Monte Carlo VaR with correlated multi-asset scenarios
- P&L attribution (Greek decomposition: delta, gamma, vega, theta, rho + unexplained)
- Multi-leg strategy pricing (straddles, strangles, spreads, butterflies, iron condors, collars)

### Chat Pricing (Python, port 9006)

NLP-powered trade parsing using Claude.

A user types natural language like *"6m BTC 70k call in 10 lots"* and the service:
1. Sends the text to Claude API with a structured system prompt
2. Claude extracts: underlying=BTC, option_type=call, strike=70000, tenor=6M, quantity=10
3. The structured result is forwarded to the Risk Engine for pricing
4. The price + Greeks are returned to the user

**Conversation context:** The service maintains per-session memory. If the user follows up with *"same trade but 65k strike"*, the service injects the previous trade context into the Claude prompt so it can resolve the reference. This is managed by a `ChatSession` object that stores the last parsed trade and pricing result, bounded to 50 messages per session to control token usage.

### Recon Service (Go, port 9007)

Reconciles internal positions against exchange-reported positions.

**Process:**
1. Fetch internal positions from PostgreSQL
2. Fetch external positions from exchange APIs
3. Compare quantity and price per instrument
4. Record any breaks (mismatches) with `NUMERIC(28,12)` precision
5. Publish results to NATS (`recon.completed.{exchange}`, `recon.break.detected`)

Breaks are stored in the `recon_breaks` table with resolution tracking — an ops user can investigate and mark a break as resolved with a reason.

---

## 5. Data Layer: PostgreSQL, Redis, NATS

### PostgreSQL Schema

Eight migration files create the schema:

**Reference data:**
- `users` — 5 roles (trader, risk_manager, ops, admin, quant), bcrypt password hashes, UNIQUE username/email
- `instruments` — 107 seeded instruments across asset classes. Shared columns (symbol, underlying, asset_class, instrument_type) plus nullable type-specific columns (option_type, strike, expiry for options; delivery_date, contract_size for futures). CHECK constraints enforce valid enums.
- `books` — Trading books (trading, hedge, house), each owned by a user

**Trade lifecycle:**
- `trade_events` — Append-only event log. Full snapshot in JSONB `payload`, change tracking in `diff`. `UNIQUE(trade_id, event_version)` for ordering. **Database trigger prevents UPDATE and DELETE.**
- `trades` — Materialized current state, linked to `latest_event_id`. Convenience table that could be rebuilt from events.

**Derived data:**
- `positions` — `UNIQUE(book_id, instrument_id)`. Net quantity, average entry price, realized P&L.
- `market_data_ticks` — Time-series with `BIGSERIAL` PK, indexed on `(instrument_id, timestamp DESC)`.
- `recon_runs` / `recon_breaks` — Audit trail for reconciliation with `NUMERIC(28,12)` precision.

### Redis

Single purpose: cache the latest market data tick per symbol.

```
Key pattern:   md:tick:{SYMBOL}     (e.g., md:tick:BTC)
Value:         JSON-encoded MarketTick
TTL:           5 minutes
Operations:    SET (write), GET (single read), MGET (batch read)
```

Redis is ephemeral. If it crashes, the next tick from the exchange repopulates the cache. No business logic depends on Redis being available — it's a pure performance optimization.

### NATS JetStream

Four durable streams carry events between services:

| Stream | Subject Pattern | Publisher | Consumers |
|--------|----------------|-----------|-----------|
| TRADES | `trade.created`, `trade.amended`, `trade.cancelled` | Trade Service | Position Service, Gateway WS |
| POSITIONS | `position.updated.{book_id}` | Position Service | Gateway WS |
| MARKETDATA | `md.{asset_class}.{symbol}` | Market Data Service | Gateway WS, Risk Engine |
| RECON | `recon.completed.{exchange}`, `recon.break.detected` | Recon Service | Gateway WS |

**Consumer durability:** Each consumer has a durable name (e.g., `position-service`, `gateway-ws-trades`) so it survives restarts and picks up where it left off. The Position Service uses `DeliverAll()` to replay all historical events on startup; the Gateway uses `DeliverNew()` since it only cares about live updates.

**Publish guarantee:** NATS publishes happen asynchronously after the database transaction commits. If NATS is down, the trade is still booked in PostgreSQL — downstream consumers catch up when NATS recovers.

---

## 6. Event Sourcing: The Core Integrity Model

Event sourcing is the most important architectural decision in Jupiter. Here's how it works and why it matters.

### The Problem

In a traditional system, when a trade is amended, you UPDATE a row in the trades table. The previous state is gone. If someone asks "what was the original price of trade X before it was amended three times?", you can't answer without an external audit log.

For a trading system, this is unacceptable. Regulators, risk managers, and compliance teams need a complete, tamper-proof history of every trade action.

### The Solution

Every trade mutation — create, amend, cancel — produces an **immutable event** in the `trade_events` table. The event contains:

- **Full snapshot** of the trade at that point in time (JSONB `payload`)
- **Diff** showing exactly what changed from the previous version (for amendments)
- **Actor ID** and **IP address** — who did this and from where
- **Reason** — why the change was made
- **Monotonic version number** — events for a given trade are sequenced 1, 2, 3, ...

The `trades` table is a **materialized projection** — a convenience view of the latest state of each trade. It's derived from the event log and can be reconstructed from it at any time.

### Immutability Enforcement

The event table has a PostgreSQL trigger that raises an exception on any UPDATE or DELETE:

```sql
CREATE OR REPLACE FUNCTION prevent_event_mutation()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'trade_events table is append-only. UPDATE and DELETE are prohibited.';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER no_update_trade_events
    BEFORE UPDATE OR DELETE ON trade_events
    FOR EACH ROW
    EXECUTE FUNCTION prevent_event_mutation();
```

This is not application-level validation that could be bypassed — it's a database-level constraint. Even a DBA running raw SQL cannot modify or delete events.

### Write Path

```
1. Application builds Trade entity + TradeEvent
2. BEGIN TRANSACTION
   a. INSERT INTO trade_events (append event with full snapshot)
   b. INSERT/UPDATE trades (update materialized view)
3. COMMIT
4. Asynchronously publish event to NATS (fire-and-forget goroutine)
```

Steps 2a and 2b are in a single ACID transaction. If either fails, both are rolled back. Step 4 is intentionally outside the transaction — NATS availability should not block trade booking. If the NATS publish fails, the trade is still booked, and downstream consumers will catch up when they can.

### Why This Matters

- **Complete audit trail**: Every trade action is recorded with who, what, when, why, and from where
- **Temporal queries**: "What was the portfolio at 3:47 PM yesterday?" — replay events up to that timestamp
- **Disaster recovery**: The `trades` table can be rebuilt by replaying `trade_events`
- **Debugging**: When something looks wrong, you can trace exactly what happened
- **Regulatory compliance**: MiFID II, Dodd-Frank, and other regulations require complete trade records

### Trade-offs

- **Storage**: Every amendment stores a full snapshot, not just the diff. This uses more disk but makes replay fast (no need to chain diffs).
- **Complexity**: Two tables to maintain instead of one. The application must keep them in sync within a transaction.
- **Query patterns**: To get current state, you query `trades`. To get history, you query `trade_events`. This is simpler than pure event sourcing where you'd have to replay events for current state.

---

## 7. Security: Authentication, Authorization, SSO

### JWT Authentication

The auth flow:

1. User sends `POST /api/v1/auth/login` with username + password
2. Auth service validates bcrypt hash against stored `password_hash`
3. On success, issues two JWTs:
   - **Access token** (24h expiry): Contains `user_id`, `username`, `role`, `exp`
   - **Refresh token** (7d expiry): Used to get a new access token without re-authenticating
4. Tokens are signed with HS256 (HMAC-SHA256) using a server-side secret

Every protected endpoint is wrapped in `middleware.JWTAuth()`, which:
1. Extracts the `Authorization: Bearer <token>` header
2. Verifies the HMAC signature
3. Checks expiration
4. Injects user claims into the request context

### Role-Based Access Control (RBAC)

Five roles with increasing privilege:

| Role | Can Do |
|------|--------|
| `trader` | Book/amend/cancel own trades, view instruments/books, price instruments, view risk |
| `quant` | Everything trader can do + model management |
| `risk_manager` | Everything trader can do + view all books, run stress tests |
| `ops` | Everything trader can do + reconciliation, break resolution |
| `admin` | Everything — create instruments, manage users, reload models |

Sensitive endpoints use `middleware.RequireRole()`:

```go
r.With(middleware.RequireRole("USER_ROLE_ADMIN", "admin")).
    Post("/instruments", cfg.InstrumentHandler.CreateInstrument)
```

### OIDC/SSO (Enterprise Single Sign-On)

For organizations using identity providers (Google Workspace, Okta, Azure AD, Keycloak), Jupiter supports OpenID Connect with:

- **Discovery**: Automatically fetches provider configuration from `/.well-known/openid-configuration`
- **PKCE (Proof Key for Code Exchange)**: Generates a random code verifier and S256 challenge to prevent authorization code interception attacks
- **State parameter**: Random value to prevent CSRF attacks during the OAuth flow
- **JWKS validation**: Downloads the provider's public keys and caches them (1-hour TTL). ID tokens are validated using RSA signature verification (SHA-256/384/512).
- **Role mapping**: Maps OIDC groups/claims to Jupiter roles via configuration (e.g., `"google-traders" → "trader"`)
- **Auto-provisioning**: If a user authenticates via SSO but doesn't have a Jupiter account, one is created automatically with the mapped role

### Gateway-Level Protections

Applied globally to all requests via middleware:

- **CORS**: Configurable origin allowlist. Prevents cross-origin requests from unauthorized domains.
- **Rate limiting**: Per-IP token bucket. Prevents brute-force attacks and abuse.
- **Structured logging**: Every request logged with method, path, status, duration, remote_addr. Enables security auditing.

---

## 8. The Frontend

### Stack

- **React 18** with functional components and hooks
- **TypeScript** for type safety (every API response has a corresponding interface)
- **Vite** for development (hot reload) and production builds
- **AG Grid** for data tables (trades, positions, Greeks)
- **Tailwind CSS** for styling (dark theme)
- **Zustand** for client state management
- **TanStack React Query** for server state (API calls with caching, polling, mutations)
- **Lucide React** for icons
- **clsx** for conditional CSS classes

### State Management Pattern

Jupiter uses two complementary state management approaches:

**Zustand stores** for client-side state that persists across page navigation:
- `authStore` — User session, JWT tokens, login/logout. Persisted to localStorage.
- `tradeStore` — Trade list and selection state. Updated from API responses and WebSocket events.
- `positionStore` — Position list and selection state.

**React Query** for server state (data fetched from APIs):
- All API calls are wrapped in `useQuery` hooks with automatic polling
- Greeks and P&L poll every 30 seconds
- Book and instrument lists are cached and shared across components
- Trade mutations use `useMutation` with cache invalidation

This split avoids a common React anti-pattern where server data is copied into a client store and manually kept in sync. React Query handles caching, deduplication, background refresh, and error states automatically.

### Key Pages

**Trade Blotter** (`TradePage.tsx`) — AG Grid table showing all trades with filtering by book, status, and date range. Create, amend, and cancel trades via modal dialogs. Real-time updates via WebSocket.

**Risk Page** (`RiskPage.tsx`) — Four tabbed views:
- **Price & Book** — Interactive pricing calculator. Select underlying, option type, strike, tenor, direction, quantity, book. Get price + Greeks, then book the trade in one click. Shows position impact preview.
- **Risk Dashboard** — Summary cards (total delta, gamma, vega, P&L) + AG Grid of per-position Greeks. Auto-refreshes every 30 seconds. WebSocket support for real-time updates.
- **Risk Slide** — Spot ladder showing how portfolio Greeks change as spot moves in customizable increments (e.g., -25% to +25% in 5% steps).
- **Stress Test** — Configurable spot/vol shock grid. Results displayed as a color-coded heat map.

**Positions Page** — Portfolio positions aggregated by book and instrument.

**Chat Pricing** — Natural language trade pricing. Type "6m BTC 70k call in 10 lots" and get a priced result.

### WebSocket Integration

The frontend maintains a persistent WebSocket connection to the Gateway. When trade events, position updates, or market data arrive via NATS, the Gateway pushes them to connected clients. Components subscribe to specific channels:

```typescript
useWebSocket('risk.greeks', (data) => {
    setAggregate(data.aggregate);
    setPositions(data.positions);
});
```

If the WebSocket connection drops, components fall back to REST polling (30-second intervals via React Query).

---

## 9. Risk and Pricing

### Option Pricing: Black-Scholes

The default pricing model implements the Black-Scholes-Merton formula for European options:

```
Call price = S * N(d1) - K * e^(-rT) * N(d2)
Put price  = K * e^(-rT) * N(-d2) - S * N(-d1)

where:
  d1 = [ln(S/K) + (r + sigma^2/2) * T] / (sigma * sqrt(T))
  d2 = d1 - sigma * sqrt(T)
  N() = cumulative normal distribution
  S = spot price, K = strike, r = risk-free rate, T = time to expiry, sigma = volatility
```

Greeks (sensitivities) are computed analytically:
- **Delta** — Price sensitivity to spot. A delta of 0.5 means the option price moves $0.50 for every $1 move in spot.
- **Gamma** — Rate of change of delta. High gamma means delta changes rapidly.
- **Vega** — Price sensitivity to volatility. Critical for options traders.
- **Theta** — Time decay. How much value the option loses per day.
- **Rho** — Price sensitivity to interest rates.

### Risk Slide (Spot Ladder)

The Risk Slide shows how portfolio Greeks change as the underlying spot price moves. It works by:

1. Loading all option positions from the trades table
2. For each bump percentage (-25%, -20%, ..., 0%, ..., +20%, +25%):
   a. Repricing every option at `spot * (1 + bump%)`
   b. Summing Greeks across all positions
   c. Computing P&L as the difference from the 0% (base) price
3. Linear positions (spot, perpetuals) contribute constant delta across all levels

This computation requires `num_positions * num_bumps` pricing calls to the risk engine. With 5 positions and 11 bump levels, that's 55 calls. The handler parallelizes these with goroutines and a semaphore (max 10 concurrent calls) to prevent overwhelming the risk engine.

### Greek Scaling

Greeks from the pricing model are per-unit. The system scales them by position size and direction:

```
Position Delta = per_unit_delta * abs(quantity) * sign(quantity)
Position Gamma = per_unit_gamma * abs(quantity)  // always positive
Position Vega  = per_unit_vega  * abs(quantity) * sign(quantity)
Position Theta = per_unit_theta * abs(quantity) * sign(quantity)
```

Gamma is not multiplied by sign because both long and short options increase portfolio gamma (you're exposed to rapid delta changes in both directions).

### Monte Carlo Pricing

For path-dependent options or when analytical solutions aren't available, the Monte Carlo model simulates price paths:

1. Generate N correlated Geometric Brownian Motion paths
2. For each path, compute the option payoff at expiry
3. Average the discounted payoffs → option price
4. Bump-and-reprice for Greeks: shift spot by a small amount, re-simulate, compute finite-difference sensitivities

Default: 100,000 paths. More paths = more accurate but slower.

### Multi-Leg Strategies

The strategy pricer handles complex options structures:
- **Straddle**: Long call + long put at same strike
- **Strangle**: Long call + long put at different strikes
- **Call/Put Spread**: Long one strike, short another
- **Butterfly**: Long 1x low strike + short 2x mid strike + long 1x high strike
- **Iron Condor**: Short strangle + long strangle at wider strikes
- **Collar**: Long put + short call (hedge on a stock position)
- **Risk Reversal**: Short put + long call (bullish on skew)

Each strategy computes aggregate Greeks, max profit/loss, breakeven points, and a payoff curve.

---

## 10. Infrastructure: Docker, Kubernetes, CI/CD

### Docker

Every service has a multi-stage Dockerfile optimized for small images:

**Go services:**
```dockerfile
FROM golang:1.24-alpine AS builder
# Build with CGO_ENABLED=0 (static binary) and stripped symbols
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/service ./cmd/service

FROM alpine:3.20
# Only ca-certificates and tzdata, ~30-50 MB total
COPY --from=builder /bin/service /usr/local/bin/service
USER nobody:nobody
```

**Python services:**
```dockerfile
FROM python:3.12-slim AS builder
# Install dependencies
RUN pip install --no-cache-dir ./services/risk-engine/

FROM python:3.12-slim
# Copy installed packages, ~150-200 MB total
USER appuser
```

### Kubernetes (Kustomize)

Three deployment tiers using Kustomize overlays:

```
deploy/
  base/           # Shared manifests (all services, infrastructure, ingress)
  overlays/
    dev/          # Name prefix: dev-, low replicas, low resources
    staging/      # Name prefix: stg-, medium replicas
    prod/         # Name prefix: prod-, high replicas, HPA, PDB
```

**Production overlay adds:**
- **HPA (Horizontal Pod Autoscaler)** — Gateway scales 3→10 replicas based on CPU (70%) and memory (80%) utilization
- **PDB (Pod Disruption Budget)** — Gateway: minimum 2 pods available during disruptions. Postgres: minimum 1 pod. Trade service: minimum 1 pod.
- **Resource limits** — Gateway: 500m-2 CPU, 512Mi-1Gi RAM. Risk Engine: 1-4 CPU, 1-4Gi RAM (needs more for Monte Carlo).

**Infrastructure** runs as StatefulSets (Postgres, NATS) with PersistentVolumeClaims for durable storage:
- Postgres: 10Gi PVC
- NATS: 5Gi PVC (JetStream data)
- Redis: `emptyDir` (ephemeral — it's just a cache)

### CI/CD (GitHub Actions)

**CI Pipeline** (9 parallel jobs on every push/PR):

| Job | What it does |
|-----|--------------|
| lint-go | golangci-lint on all Go services |
| lint-python | Ruff check + format on Python services |
| lint-frontend | ESLint + TypeScript type checking |
| test-go | Go tests with race detection and coverage (uses Postgres, Redis, NATS containers) |
| test-python | pytest with coverage for risk-engine and chat-pricing |
| test-frontend | npm test with coverage |
| build-go | Builds all 6 Go binaries (depends on lint + test passing) |
| build-docker | Multi-stage Docker builds for all 9 services (matrix strategy) |
| security-scan | govulncheck (Go), pip-audit (Python), Trivy filesystem scan |

**Deploy Pipeline** (triggered by tags):
- `v*-rc*` tags → deploy to staging
- `v*` tags → deploy to production
- Uses `kustomize edit set image` to update image tags, then `kubectl apply`
- Post-deploy smoke tests verify health endpoints

### Makefile

30+ targets for local development:

```bash
make infra          # Start Postgres, Redis, NATS containers
make migrate        # Run all SQL migrations
make seed           # Seed instruments and test data
make build          # Build all Go binaries
make test           # Run all tests (Go, Python, frontend)
make lint           # Lint all code
make docker-up      # Full stack via Docker Compose
make dev            # One-command dev setup: infra + migrate + seed
make load-test-smoke # Run k6 smoke test
```

---

## 11. Monitoring and Observability

### Prometheus Metrics

**Go services** expose metrics via middleware that wraps every HTTP request:
- `jupiter_http_requests_total` — Counter by method, path, status code
- `jupiter_http_request_duration_seconds` — Histogram with default buckets
- `jupiter_http_requests_in_flight` — Gauge of concurrent requests
- `jupiter_ws_connections_active` — Gauge of WebSocket connections

**Python services** expose domain-specific metrics:
- `jupiter_risk_pricing_requests_total` — Counter by model, instrument type, status
- `jupiter_risk_pricing_duration_seconds` — Histogram with fine-grained buckets (1ms to 2.5s)
- `jupiter_risk_models_loaded` — Gauge
- `jupiter_chat_claude_api_duration_seconds` — Histogram for Claude API call latency
- `jupiter_chat_active_sessions` — Gauge

All services expose a `/metrics` endpoint scraped by Prometheus.

### Grafana Dashboards

Four pre-built dashboards:

1. **Jupiter Overview** — System-wide: requests/sec, p95 latency, error rate, in-flight requests
2. **Risk Engine** — Pricing throughput by model, latency percentiles (p50/p95/p99), NATS message rates
3. **Trading** — Trades created/amended/cancelled per minute, position changes, order book depth
4. **Chat Pricing** — Parse request rates, Claude API call duration, active sessions

### Structured Logging

Every HTTP request is logged with:
```json
{
  "time": "2026-02-26T18:54:47.143Z",
  "level": "INFO",
  "msg": "http request",
  "method": "POST",
  "path": "/api/v1/risk/slide",
  "status": 200,
  "duration": 234567,
  "remote_addr": "[::1]:53146",
  "user_agent": "Mozilla/5.0..."
}
```

Go services use `slog` (structured logging from the standard library). Python services use standard `logging` with JSON formatting.

---

## 12. Load Testing

Ten k6 load test scripts cover different failure modes:

| Test | What it Validates |
|------|-------------------|
| **Smoke** | All endpoints reachable, 0% failure rate, baseline health |
| **Trade Stress** | Ramp 5→50 VUs creating trades. Amend + cancel lifecycle. p95 < 800ms |
| **Pricing Stress** | Ramp 2→30 VUs pricing instruments. p95 < 2000ms |
| **Chat Stress** | Claude API + pricing under concurrent load |
| **Position Stress** | Position queries under load |
| **Recon Stress** | Reconciliation under load |
| **WebSocket** | WebSocket connection stress test |
| **Soak** | 30-minute sustained 50 req/sec. Detects memory leaks and degradation |
| **Spike** | Two sudden traffic surges (5→200→5→200 VUs). Tests auto-scaling |
| **Breakpoint** | Ramp 10→1000 req/sec to find the system's breaking point |

Tests are runnable locally (`make load-test-smoke`) or via CI (`gh workflow run load-test`).

---

## 13. Design Decisions and Trade-offs

### 1. Event Sourcing vs. Simple CRUD

**Decision**: Use event sourcing for trades.

**Pros**: Complete audit trail, temporal queries, disaster recovery via replay, regulatory compliance.

**Cons**: More storage (full snapshots per event), two tables to maintain, more complex write path, developers need to understand the pattern.

**Why we chose it**: For a trading system, the audit trail is non-negotiable. The added complexity is justified by the integrity guarantees. The dual-write (events + materialized trades) is a pragmatic middle ground — we get the benefits of event sourcing without forcing all read queries to replay events.

### 2. Microservices vs. Monolith

**Decision**: 8 microservices.

**Pros**: Independent deployment, language flexibility (Go + Python), failure isolation, team scalability.

**Cons**: Distributed system complexity (network failures, eventual consistency, debugging across services), operational overhead (8 deployments to manage), inter-service latency.

**Why we chose it**: The natural language boundary between "pricing computation" (Python/NumPy) and "trade booking" (Go/PostgreSQL) makes microservices a clear win. A quant updating the Black-Scholes model shouldn't require redeploying the trade service. The services communicate via well-defined protobuf contracts and NATS events.

### 3. NATS vs. Kafka

**Decision**: NATS JetStream for the event bus.

**Pros**: Lightweight (~10 MB memory), sub-millisecond latency, simple clustering, built-in key-value store, no JVM dependency.

**Cons**: Smaller ecosystem than Kafka, no equivalent to Kafka Connect/Streams/ksqlDB, fewer operational tools, less battle-tested at extreme scale.

**Why we chose it**: Jupiter handles thousands of trades/day and tens of thousands of ticks/sec — well within NATS's capabilities. Kafka's ecosystem advantages (Connect, Streams) aren't needed since our services are custom-built. The operational simplicity of NATS (single binary, no ZooKeeper/KRaft) reduces infrastructure burden.

### 4. Direct DB Mode vs. Full gRPC Stack

**Decision**: Gateway can talk directly to PostgreSQL in dev mode, bypassing gRPC services.

**Pros**: Dramatically simpler local development — run 1 Go binary + 2 Python processes instead of 8 services. Faster iteration cycle. No protobuf code generation needed for frontend changes.

**Cons**: Two code paths to maintain (direct DB handlers + gRPC proxy handlers). Risk of behavior divergence between dev and prod modes.

**Why we chose it**: Developer experience matters. If booting the system requires starting 8 services + 3 infrastructure components, developers won't do it. The direct DB handlers reuse the same SQL queries and business logic as the gRPC services, minimizing divergence risk.

### 5. Zustand + React Query vs. Redux

**Decision**: Zustand for client state, React Query for server state.

**Pros**: Minimal boilerplate (Zustand is ~1 KB), clear separation between client state (auth, UI preferences) and server state (trades, positions, Greeks). React Query handles caching, deduplication, background refresh, and optimistic updates automatically.

**Cons**: Less mature ecosystem than Redux. No Redux DevTools (though Zustand has its own). Fewer examples and tutorials available.

**Why we chose it**: For a trading dashboard, 90% of state is server-driven — it comes from API calls and WebSocket updates. React Query handles this better than Redux with far less code. Zustand handles the remaining 10% (auth tokens, UI state) without the ceremony of actions, reducers, and middleware.

### 6. Append-Only Events with Database Trigger vs. Application-Level Enforcement

**Decision**: Use a PostgreSQL trigger to enforce immutability, not just application code.

**Pros**: Cannot be bypassed by application bugs, admin scripts, or direct SQL access. Defense in depth.

**Cons**: Triggers add slight overhead to INSERT operations. Developers unfamiliar with the pattern may be confused when DELETE/UPDATE fails.

**Why we chose it**: Application-level checks can always be bypassed — a bug, a migration script, or a developer running a "quick fix" in production. A database trigger is the last line of defense. For an audit log that regulators may inspect, this level of protection is warranted.

### 7. Hardcoded Spot Defaults vs. Live Market Data Lookup

**Decision**: Risk computations use hardcoded spot defaults when Redis/market data is unavailable.

**Pros**: Risk computation always works, even without running the market data service. Simplifies local development.

**Cons**: Stale prices produce inaccurate Greeks. In production, the risk engine should use live market data.

**Why we chose it**: This is a pragmatic concession for development. The `spotDefaults` map in `risk_greeks.go` and `SPOT_DEFAULTS` in the frontend provide reasonable starting values for common underlyings. In production, these would be replaced by Redis lookups to `md:tick:{symbol}` with the hardcoded values as a fallback.

### 8. Concurrent Pricing with Semaphore vs. Sequential

**Decision**: The Risk Slide fires goroutines for each pricing call, bounded by a semaphore of 10.

**Pros**: 55 pricing calls complete in ~500ms instead of ~2750ms (55 * 50ms each).

**Cons**: Can overwhelm the risk engine if the semaphore is too large. More complex error handling. Resource consumption spikes during computation.

**Why we chose it**: The risk slide is a user-initiated computation that should feel responsive. A 3-second wait would be unacceptable UX. The semaphore of 10 balances throughput against risk engine capacity. Each goroutine writes to a unique cell in a pre-allocated matrix, so no mutex is needed for the result aggregation.

### 9. Multi-Stage Docker Builds

**Decision**: All Dockerfiles use multi-stage builds.

**Pros**: Go images are ~30-50 MB (alpine + static binary). Python images are ~150-200 MB (slim + installed packages). No build tools, source code, or intermediate artifacts in production images. Smaller attack surface.

**Cons**: Build cache invalidation can slow CI builds. Multi-stage adds complexity to Dockerfiles.

**Why we chose it**: Image size directly impacts deployment speed (pull time), startup time, and security surface area. A 40 MB Go image starts in <1 second. A 1 GB image with a full Ubuntu base takes 10+ seconds and contains thousands of unnecessary packages.

### 10. Protobuf Service Definitions with Local Dev Bypass

**Decision**: Define service contracts in protobuf, but don't require them for local development.

**Pros**: Services have well-defined, language-neutral contracts. Generated code ensures type safety. Backward compatibility can be validated with `buf lint`.

**Cons**: Protobuf adds a code generation step. Proto definitions can drift from actual implementations if not enforced in CI.

**Why we chose it**: Protobuf is the industry standard for service-to-service communication in microservice architectures. The generated Go and Python stubs ensure the Gateway and backend services agree on message formats. The local development bypass (direct DB handlers) means developers don't need protobuf tooling installed for frontend work.

---

## Appendix: Quick Reference

### Running Locally

```bash
# 1. Start infrastructure
docker compose up -d postgres redis nats

# 2. Run migrations
for f in migrations/*.up.sql; do
  docker exec -i jupiter-postgres psql -U jupiter -d jupiter < "$f"
done

# 3. Build and start services
go build -o bin/gateway ./services/gateway/cmd/gateway/
export DATABASE_URL="postgres://jupiter:jupiter_dev@localhost:5432/jupiter?sslmode=disable"
./bin/gateway &
cd services/risk-engine && python -m risk_engine.main &
cd frontend && npm run dev
```

### Service Ports

| Service | Port | Protocol |
|---------|------|----------|
| Gateway | 8080 | HTTP + WebSocket |
| Trade | 9001 | gRPC |
| Auth | 9002 | gRPC |
| Market Data | 9003 | gRPC |
| Position | 9004 | gRPC |
| Risk Engine | 9005 | HTTP (FastAPI) |
| Chat Pricing | 9006 | HTTP (FastAPI) |
| Recon | 9007 | gRPC |
| Frontend | 3000 | HTTP (Vite dev) |
| PostgreSQL | 5432 | PostgreSQL wire protocol |
| Redis | 6379 | RESP |
| NATS | 4222 (client), 8222 (monitoring) | NATS protocol |

### Key Files

| File | Purpose |
|------|---------|
| `services/gateway/internal/router/router.go` | All API route definitions |
| `services/gateway/internal/handler/risk_greeks.go` | Greeks computation + risk slide |
| `services/trade/internal/service/trade_service.go` | Trade lifecycle (event sourcing write path) |
| `services/risk-engine/src/risk_engine/models/` | Pricing model implementations |
| `services/auth/internal/oidc/` | SSO/OIDC implementation |
| `migrations/004_create_trade_events.up.sql` | Event store schema + immutability trigger |
| `frontend/src/pages/RiskPage.tsx` | Risk dashboard entry point |
| `frontend/src/components/risk/` | Pricing calculator, risk dashboard, risk slide, stress test |
| `proto/jupiter/` | All protobuf service definitions |
| `deploy/` | Kubernetes manifests (base + dev/staging/prod overlays) |
| `.github/workflows/` | CI, deploy, and load test pipelines |
| `docker-compose.yml` | Full stack local development |
