"""Prometheus metrics for the Chat Pricing service."""

from prometheus_client import Counter, Histogram, Gauge, Info

SERVICE_INFO = Info("jupiter_chat_pricing", "Chat Pricing service information")

PARSE_REQUESTS = Counter(
    "jupiter_chat_parse_requests_total",
    "Total parse requests",
    ["status"],
)
PARSE_DURATION = Histogram(
    "jupiter_chat_parse_duration_seconds",
    "Claude API parse duration",
    buckets=[0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0, 30.0],
)
CHAT_PRICING_REQUESTS = Counter(
    "jupiter_chat_pricing_requests_total",
    "Total chat pricing requests",
    ["status"],
)
CHAT_PRICING_DURATION = Histogram(
    "jupiter_chat_pricing_duration_seconds",
    "End-to-end chat pricing duration",
    buckets=[0.1, 0.5, 1.0, 2.5, 5.0, 10.0, 30.0],
)
CLAUDE_API_CALLS = Counter(
    "jupiter_chat_claude_api_calls_total",
    "Total Claude API calls",
    ["status"],
)
CLAUDE_API_DURATION = Histogram(
    "jupiter_chat_claude_api_duration_seconds",
    "Claude API call duration",
    buckets=[0.5, 1.0, 2.5, 5.0, 10.0, 30.0, 60.0],
)
ACTIVE_SESSIONS = Gauge(
    "jupiter_chat_active_sessions",
    "Number of active chat sessions",
)
SPOT_LOOKUPS = Counter(
    "jupiter_chat_spot_lookups_total",
    "Spot price lookups",
    ["source"],
)
