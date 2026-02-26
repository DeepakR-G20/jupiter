"""Configuration for the Chat Pricing service.

Settings are loaded from environment variables with the JUPITER_ prefix.
For example, JUPITER_ANTHROPIC_API_KEY sets the anthropic_api_key field.
"""

from pydantic_settings import BaseSettings


class Settings(BaseSettings):
    """Chat Pricing service configuration."""

    anthropic_api_key: str = ""
    chat_pricing_port: int = 9006
    claude_model: str = "claude-sonnet-4-20250514"
    nats_url: str = "nats://localhost:4222"
    risk_engine_addr: str = "localhost:9005"

    # Default market parameters for Phase 1 (when no market data feed)
    default_vol: float = 0.80
    default_rate: float = 0.05

    # Redis for market data lookups (spot prices, etc.)
    redis_url: str = "redis://localhost:6379"

    model_config = {"env_prefix": "JUPITER_"}
