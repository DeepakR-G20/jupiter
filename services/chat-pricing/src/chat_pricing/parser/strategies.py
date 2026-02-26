"""Multi-leg option strategy parser for the Jupiter Chat Pricing service.

Recognizes and constructs common multi-leg option structures such as
straddles, strangles, spreads, butterflies, iron condors, collars,
and risk reversals from natural-language trade descriptions.
"""

from dataclasses import dataclass, field
from typing import List, Optional


# ---------------------------------------------------------------------------
# Data classes
# ---------------------------------------------------------------------------


@dataclass
class StrategyLeg:
    """A single leg of a multi-leg strategy.

    Attributes:
        direction: "buy" or "sell".
        option_type: "call" or "put".
        strike: The strike price for this leg.
        quantity_ratio: Relative quantity to the strategy notional.
            Positive means the leg is in the same direction as the overall
            strategy; negative means the opposite.  For example, in a
            butterfly the middle leg has quantity_ratio = -2.0.
    """

    direction: str  # "buy" or "sell"
    option_type: str  # "call" or "put"
    strike: float
    quantity_ratio: float  # relative to strategy notional (e.g., 1.0, -1.0, 0.5)


@dataclass
class ParsedStrategy:
    """A fully-parsed multi-leg strategy.

    Attributes:
        strategy_name: Canonical name of the strategy.  One of:
            "straddle", "strangle", "call_spread", "put_spread",
            "butterfly", "iron_condor", "collar", "risk_reversal".
        underlying: Underlying asset ticker (e.g. "BTC", "ETH").
        legs: Ordered list of StrategyLeg objects.
        expiry_tenor: Relative expiry tenor such as "3M", "6M", "1Y".
        expiry_date: Explicit expiry date in ISO 8601 format.
        notional: Overall notional for the strategy.
        notional_ccy: Currency or unit of the notional.
        exchange: Optional exchange name.
    """

    strategy_name: str
    underlying: str
    legs: List[StrategyLeg]
    expiry_tenor: Optional[str] = None
    expiry_date: Optional[str] = None
    notional: float = 1.0
    notional_ccy: str = "contracts"
    exchange: Optional[str] = None


# ---------------------------------------------------------------------------
# Strategy keywords used for detection
# ---------------------------------------------------------------------------

_STRATEGY_KEYWORDS: dict[str, list[str]] = {
    "straddle": ["straddle"],
    "strangle": ["strangle"],
    "call_spread": [
        "call spread",
        "bull call spread",
        "bull spread",
        "call debit spread",
    ],
    "put_spread": [
        "put spread",
        "bear put spread",
        "bear spread",
        "put debit spread",
    ],
    "butterfly": ["butterfly", "fly"],
    "iron_condor": ["iron condor", "condor"],
    "collar": ["collar"],
    "risk_reversal": ["risk reversal", "risk-reversal", "rr", "risk rev"],
}


# ---------------------------------------------------------------------------
# Strategy detection
# ---------------------------------------------------------------------------


def detect_strategy(parsed_trade_dict: dict) -> Optional[str]:
    """Detect whether a parsed trade description refers to a known strategy.

    The function looks for strategy keywords in the ``original_message``
    field stored inside the ``extra`` dict of a ParsedTrade, or in a
    top-level ``raw_input`` key that callers may attach.

    Args:
        parsed_trade_dict: A dictionary representation of a ParsedTrade
            (or any dict that might contain an ``extra`` or ``raw_input``
            key with the original user message).

    Returns:
        The canonical strategy name (e.g. ``"straddle"``) if a known
        strategy is detected, or ``None`` if the input does not match
        any known strategy pattern.
    """
    # Gather text to search from various possible locations
    text_sources: list[str] = []

    raw = parsed_trade_dict.get("raw_input", "")
    if raw:
        text_sources.append(raw)

    extra = parsed_trade_dict.get("extra", {})
    if isinstance(extra, dict):
        msg = extra.get("original_message", "")
        if msg:
            text_sources.append(msg)

    # Also check top-level strategy_name if already set
    sn = parsed_trade_dict.get("strategy_name", "")
    if sn:
        text_sources.append(sn)

    search_text = " ".join(text_sources).lower()

    if not search_text:
        return None

    for strategy_name, keywords in _STRATEGY_KEYWORDS.items():
        for kw in keywords:
            if kw in search_text:
                return strategy_name

    return None


# ---------------------------------------------------------------------------
# Strategy leg builders
# ---------------------------------------------------------------------------


def build_strategy_legs(
    strategy_name: str,
    strikes: List[float],
    direction: str = "buy",
) -> List[StrategyLeg]:
    """Build the constituent legs for a named multi-leg strategy.

    The ``direction`` parameter controls the overall direction of the
    strategy.  For example, ``direction="buy"`` on a straddle means buying
    both legs; ``direction="sell"`` means selling both legs.

    Args:
        strategy_name: One of the canonical strategy names.
        strikes: Ordered list of strike prices.  The required number of
            strikes depends on the strategy:
            - straddle: 1 strike (ATM)
            - strangle: 2 strikes (lower put, higher call)
            - call_spread: 2 strikes (lower buy, higher sell)
            - put_spread: 2 strikes (lower sell, higher buy)
            - butterfly: 3 strikes (lower, middle, upper)
            - iron_condor: 4 strikes (put buy, put sell, call sell, call buy)
            - collar: 2 strikes (lower put, higher call)
            - risk_reversal: 2 strikes (lower put sell, higher call buy)
        direction: "buy" or "sell" for the overall strategy direction.

    Returns:
        List of StrategyLeg objects defining the strategy.

    Raises:
        ValueError: If the number of strikes does not match the strategy
            or the strategy name is not recognized.
    """
    buy = "buy" if direction == "buy" else "sell"
    sell = "sell" if direction == "buy" else "buy"

    strikes = sorted(strikes)

    if strategy_name == "straddle":
        if len(strikes) < 1:
            raise ValueError("Straddle requires at least 1 strike")
        k = strikes[0]
        return [
            StrategyLeg(direction=buy, option_type="call", strike=k, quantity_ratio=1.0),
            StrategyLeg(direction=buy, option_type="put", strike=k, quantity_ratio=1.0),
        ]

    elif strategy_name == "strangle":
        if len(strikes) < 2:
            raise ValueError("Strangle requires 2 strikes (lower put, higher call)")
        k_low, k_high = strikes[0], strikes[1]
        return [
            StrategyLeg(direction=buy, option_type="put", strike=k_low, quantity_ratio=1.0),
            StrategyLeg(direction=buy, option_type="call", strike=k_high, quantity_ratio=1.0),
        ]

    elif strategy_name == "call_spread":
        if len(strikes) < 2:
            raise ValueError("Call spread requires 2 strikes (lower buy, higher sell)")
        k_low, k_high = strikes[0], strikes[1]
        return [
            StrategyLeg(direction=buy, option_type="call", strike=k_low, quantity_ratio=1.0),
            StrategyLeg(direction=sell, option_type="call", strike=k_high, quantity_ratio=-1.0),
        ]

    elif strategy_name == "put_spread":
        if len(strikes) < 2:
            raise ValueError("Put spread requires 2 strikes (lower sell, higher buy)")
        k_low, k_high = strikes[0], strikes[1]
        return [
            StrategyLeg(direction=sell, option_type="put", strike=k_low, quantity_ratio=-1.0),
            StrategyLeg(direction=buy, option_type="put", strike=k_high, quantity_ratio=1.0),
        ]

    elif strategy_name == "butterfly":
        if len(strikes) < 3:
            raise ValueError("Butterfly requires 3 strikes (lower, middle, upper)")
        k_low, k_mid, k_high = strikes[0], strikes[1], strikes[2]
        return [
            StrategyLeg(direction=buy, option_type="call", strike=k_low, quantity_ratio=1.0),
            StrategyLeg(direction=sell, option_type="call", strike=k_mid, quantity_ratio=-2.0),
            StrategyLeg(direction=buy, option_type="call", strike=k_high, quantity_ratio=1.0),
        ]

    elif strategy_name == "iron_condor":
        if len(strikes) < 4:
            raise ValueError(
                "Iron condor requires 4 strikes "
                "(put buy, put sell, call sell, call buy)"
            )
        k_put_buy, k_put_sell, k_call_sell, k_call_buy = (
            strikes[0],
            strikes[1],
            strikes[2],
            strikes[3],
        )
        return [
            StrategyLeg(direction=buy, option_type="put", strike=k_put_buy, quantity_ratio=1.0),
            StrategyLeg(direction=sell, option_type="put", strike=k_put_sell, quantity_ratio=-1.0),
            StrategyLeg(direction=sell, option_type="call", strike=k_call_sell, quantity_ratio=-1.0),
            StrategyLeg(direction=buy, option_type="call", strike=k_call_buy, quantity_ratio=1.0),
        ]

    elif strategy_name == "collar":
        if len(strikes) < 2:
            raise ValueError("Collar requires 2 strikes (lower put, higher call)")
        k_low, k_high = strikes[0], strikes[1]
        return [
            StrategyLeg(direction=buy, option_type="put", strike=k_low, quantity_ratio=1.0),
            StrategyLeg(direction=sell, option_type="call", strike=k_high, quantity_ratio=-1.0),
        ]

    elif strategy_name == "risk_reversal":
        if len(strikes) < 2:
            raise ValueError(
                "Risk reversal requires 2 strikes (lower put sell, higher call buy)"
            )
        k_low, k_high = strikes[0], strikes[1]
        return [
            StrategyLeg(direction=sell, option_type="put", strike=k_low, quantity_ratio=-1.0),
            StrategyLeg(direction=buy, option_type="call", strike=k_high, quantity_ratio=1.0),
        ]

    else:
        raise ValueError(f"Unknown strategy: {strategy_name!r}")


def build_parsed_strategy(
    strategy_name: str,
    underlying: str,
    strikes: List[float],
    direction: str = "buy",
    expiry_tenor: Optional[str] = None,
    expiry_date: Optional[str] = None,
    notional: float = 1.0,
    notional_ccy: str = "contracts",
    exchange: Optional[str] = None,
) -> ParsedStrategy:
    """Convenience function: build a complete ParsedStrategy in one call.

    Combines ``build_strategy_legs`` with the strategy metadata to produce
    a ready-to-price ``ParsedStrategy``.

    Args:
        strategy_name: Canonical strategy name (see ``build_strategy_legs``).
        underlying: Underlying asset ticker.
        strikes: Ordered list of strikes for the strategy.
        direction: Overall strategy direction ("buy" or "sell").
        expiry_tenor: Relative expiry tenor (e.g. "3M").
        expiry_date: Explicit ISO expiry date.
        notional: Trade notional.
        notional_ccy: Notional currency / unit.
        exchange: Optional exchange name.

    Returns:
        A fully populated ParsedStrategy.
    """
    legs = build_strategy_legs(strategy_name, strikes, direction)
    return ParsedStrategy(
        strategy_name=strategy_name,
        underlying=underlying,
        legs=legs,
        expiry_tenor=expiry_tenor,
        expiry_date=expiry_date,
        notional=notional,
        notional_ccy=notional_ccy,
        exchange=exchange,
    )
