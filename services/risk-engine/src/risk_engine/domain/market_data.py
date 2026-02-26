from dataclasses import dataclass, field
from typing import Dict, Any, Optional, List


@dataclass
class MarketData:
    """Market data snapshot for risk computations."""

    instrument_id: str
    spot: float
    risk_free_rate: float = 0.05
    dividend_yield: float = 0.0
    volatility: float = 0.20
    bid: Optional[float] = None
    ask: Optional[float] = None
    historical_returns: Optional[List[float]] = None
    extra: Dict[str, Any] = field(default_factory=dict)


@dataclass
class MarketDataStore:
    """Container for market data keyed by instrument_id."""

    data: Dict[str, MarketData] = field(default_factory=dict)

    def get(self, instrument_id: str) -> Optional[MarketData]:
        return self.data.get(instrument_id)

    def set(self, market_data: MarketData) -> None:
        self.data[market_data.instrument_id] = market_data
