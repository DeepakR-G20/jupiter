"""Spot price lookup for the Chat Pricing service.

Provides spot prices for common underlyings. Tries Redis first (if configured),
then falls back to hardcoded reasonable defaults for Phase 3.
"""

import logging
from typing import Optional

logger = logging.getLogger(__name__)


class SpotPriceLookup:
    """Look up spot prices for common underlyings.

    Strategy:
      1. Try Redis (key format: ``md:tick:{symbol}``) if a Redis URL is configured.
      2. Fall back to a hardcoded default map for well-known symbols.
      3. Return None if the symbol is completely unknown.
    """

    DEFAULTS: dict[str, float] = {
        # Crypto
        "BTC": 68000.0,
        "ETH": 3500.0,
        "SOL": 145.0,
        "AVAX": 38.0,
        "DOGE": 0.16,
        "XRP": 0.62,
        "BNB": 580.0,
        "ADA": 0.65,
        "DOT": 8.50,
        "MATIC": 0.85,
        "LINK": 18.0,
        "LTC": 85.0,
        # US Equities
        "AAPL": 175.0,
        "MSFT": 420.0,
        "GOOGL": 155.0,
        "AMZN": 185.0,
        "NVDA": 880.0,
        "META": 500.0,
        "TSLA": 175.0,
        "SPY": 520.0,
        "QQQ": 445.0,
        # Equity Futures
        "ES": 5250.0,
        "NQ": 18500.0,
        "YM": 39000.0,
        "RTY": 2050.0,
        # Commodities
        "GC": 2350.0,   # Gold
        "SI": 28.0,     # Silver
        "CL": 78.0,     # Crude Oil (WTI)
        "NG": 2.50,     # Natural Gas
        # FX (major pairs expressed as price of 1 unit of base)
        "EURUSD": 1.085,
        "GBPUSD": 1.27,
        "USDJPY": 150.0,
        "AUDUSD": 0.66,
        "USDCAD": 1.36,
        "USDCHF": 0.88,
    }

    def __init__(self, redis_url: str = ""):
        """Initialize with an optional Redis URL.

        Args:
            redis_url: Redis connection URL. If empty or connection fails,
                       falls back to hardcoded defaults only.
        """
        self._redis = None
        self._redis_url = redis_url

        if redis_url:
            try:
                import redis as redis_lib
                self._redis = redis_lib.Redis.from_url(
                    redis_url, decode_responses=True, socket_connect_timeout=2
                )
                # Test connectivity (non-blocking — will fail fast if Redis is down)
                self._redis.ping()
                logger.info("SpotPriceLookup connected to Redis at %s", redis_url)
            except Exception as exc:
                logger.warning(
                    "SpotPriceLookup could not connect to Redis (%s). "
                    "Falling back to hardcoded defaults. Error: %s",
                    redis_url,
                    exc,
                )
                self._redis = None

    async def get_spot(self, underlying: str) -> Optional[float]:
        """Retrieve the spot price for *underlying*.

        Args:
            underlying: The symbol to look up (e.g. ``"BTC"``, ``"AAPL"``).

        Returns:
            The spot price as a float, or ``None`` if the symbol is unknown.
        """
        symbol = underlying.upper().strip()

        # 1. Try Redis
        if self._redis is not None:
            try:
                val = self._redis.get(f"md:tick:{symbol}")
                if val is not None:
                    spot = float(val)
                    logger.debug("Spot for %s from Redis: %s", symbol, spot)
                    return spot
            except Exception as exc:
                logger.warning(
                    "Redis lookup failed for %s: %s. Falling back to defaults.",
                    symbol,
                    exc,
                )

        # 2. Hardcoded defaults
        if symbol in self.DEFAULTS:
            logger.debug("Spot for %s from defaults: %s", symbol, self.DEFAULTS[symbol])
            return self.DEFAULTS[symbol]

        logger.warning("No spot price available for %s", symbol)
        return None

    def get_spot_sync(self, underlying: str) -> Optional[float]:
        """Synchronous version of :meth:`get_spot` for non-async callers.

        Args:
            underlying: The symbol to look up.

        Returns:
            The spot price as a float, or ``None`` if the symbol is unknown.
        """
        symbol = underlying.upper().strip()

        if self._redis is not None:
            try:
                val = self._redis.get(f"md:tick:{symbol}")
                if val is not None:
                    return float(val)
            except Exception as exc:
                logger.warning("Redis lookup failed for %s: %s", symbol, exc)

        return self.DEFAULTS.get(symbol)
