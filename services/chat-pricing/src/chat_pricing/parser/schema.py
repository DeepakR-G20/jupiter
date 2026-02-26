from pydantic import BaseModel
from typing import List, Optional


class ParsedTrade(BaseModel):
    underlying: str                      # "BTC", "ETH", "AAPL", "EURUSD"
    instrument_type: str                 # "option", "future", "forward", "swap"
    option_type: Optional[str] = None    # "call" or "put"
    strike: Optional[float] = None
    expiry_tenor: Optional[str] = None   # "6M", "3M", "1Y"
    expiry_date: Optional[str] = None    # ISO date if explicitly given
    notional: float
    notional_ccy: str                    # "BTC", "USD", "contracts"
    direction: str = "buy"               # "buy" or "sell"
    exchange: Optional[str] = None


class PricingResult(BaseModel):
    price: float
    delta: Optional[float] = None
    gamma: Optional[float] = None
    vega: Optional[float] = None
    theta: Optional[float] = None
    rho: Optional[float] = None
    implied_vol: Optional[float] = None
    spot_ref: Optional[float] = None
    pricing_model: str = ""


class ChatPricingResponse(BaseModel):
    success: bool
    display_message: str
    parsed_trade: Optional[ParsedTrade] = None
    pricing_result: Optional[PricingResult] = None
    error_message: Optional[str] = None


# ---------------------------------------------------------------------------
# Multi-leg strategy models
# ---------------------------------------------------------------------------


class ParsedStrategyTrade(BaseModel):
    """Structured representation of a multi-leg option strategy.

    Attributes:
        strategy_name: Canonical strategy name.  One of: "straddle",
            "strangle", "call_spread", "put_spread", "butterfly",
            "iron_condor", "collar", "risk_reversal".
        underlying: Underlying asset ticker (e.g. "BTC", "ETH").
        strikes: Ordered (ascending) list of strike prices.
        expiry_tenor: Relative expiry tenor (e.g. "3M").
        expiry_date: Explicit ISO date if provided.
        notional: Strategy notional (default 1).
        notional_ccy: Notional currency or unit.
        direction: Overall strategy direction ("buy" or "sell").
        exchange: Optional exchange name.
    """

    strategy_name: str  # "straddle", "strangle", "call_spread", etc.
    underlying: str
    strikes: List[float]  # ordered list of strikes for the strategy
    expiry_tenor: Optional[str] = None
    expiry_date: Optional[str] = None
    notional: float = 1.0
    notional_ccy: str = "contracts"
    direction: str = "buy"  # overall direction
    exchange: Optional[str] = None


class StrategyPricingResponse(BaseModel):
    """API response for a strategy pricing request.

    Attributes:
        success: Whether pricing succeeded.
        display_message: Human-readable summary for the frontend.
        strategy_name: Canonical strategy name.
        parsed_strategy: The parsed strategy trade, if parsing succeeded.
        pricing_result: Full pricing analytics as a dict, if pricing succeeded.
        error_message: Error details if the request failed.
    """

    success: bool
    display_message: str
    strategy_name: str
    parsed_strategy: Optional[ParsedStrategyTrade] = None
    pricing_result: Optional[dict] = None  # StrategyPricingResult as dict
    error_message: Optional[str] = None
