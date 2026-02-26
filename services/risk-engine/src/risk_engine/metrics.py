"""Prometheus metrics for the Risk Engine."""

from prometheus_client import Counter, Histogram, Gauge, Info

SERVICE_INFO = Info("jupiter_risk_engine", "Risk Engine service information")

PRICING_REQUESTS = Counter(
    "jupiter_risk_pricing_requests_total",
    "Total pricing requests",
    ["model", "instrument_type", "status"],
)
PRICING_DURATION = Histogram(
    "jupiter_risk_pricing_duration_seconds",
    "Pricing request duration",
    ["model"],
    buckets=[0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5],
)
RISK_COMPUTE_CYCLES = Counter(
    "jupiter_risk_compute_cycles_total",
    "Total risk computation cycles",
    ["status"],
)
RISK_COMPUTE_DURATION = Histogram(
    "jupiter_risk_compute_duration_seconds",
    "Risk computation cycle duration",
    buckets=[0.01, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0],
)
POSITIONS_TRACKED = Gauge(
    "jupiter_risk_positions_tracked",
    "Number of positions currently tracked",
)
BOOKS_TRACKED = Gauge(
    "jupiter_risk_books_tracked",
    "Number of books currently tracked",
)
MODELS_LOADED = Gauge(
    "jupiter_risk_models_loaded",
    "Number of pricing models loaded",
)
NATS_MESSAGES_RECEIVED = Counter(
    "jupiter_risk_nats_messages_received_total",
    "NATS messages received",
    ["subject"],
)
NATS_MESSAGES_PUBLISHED = Counter(
    "jupiter_risk_nats_messages_published_total",
    "NATS messages published",
    ["subject"],
)
