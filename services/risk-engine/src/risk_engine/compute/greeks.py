"""Portfolio-level Greeks aggregation."""

from dataclasses import dataclass, field
from typing import Dict, List, Optional

from ..domain.market_data import MarketDataStore
from ..domain.position import Position
from ..models.base import PricingInput, PricingOutput
from ..models.registry import ModelRegistry


@dataclass
class PortfolioGreeks:
    """Aggregated Greeks for a portfolio or book."""

    delta: float = 0.0
    gamma: float = 0.0
    vega: float = 0.0
    theta: float = 0.0
    rho: float = 0.0


def _build_pricing_input(position: Position, market_data_store: MarketDataStore) -> Optional[PricingInput]:
    """Build a PricingInput from a position and market data."""
    md = market_data_store.get(position.instrument_id)
    if md is None:
        return None

    strike = position.strike if position.strike is not None else md.spot
    expiry = position.expiry_years if position.expiry_years is not None else 0.0

    return PricingInput(
        instrument_type=position.instrument_type,
        option_type=position.option_type,
        spot=md.spot,
        strike=strike,
        time_to_expiry=expiry,
        risk_free_rate=md.risk_free_rate,
        dividend_yield=md.dividend_yield,
        volatility=md.volatility,
        notional=position.notional,
        extra=position.extra,
    )


def aggregate_greeks(
    positions: List[Position],
    market_data: MarketDataStore,
    registry: ModelRegistry,
    model_name: str = "black_scholes",
) -> Dict[str, PortfolioGreeks]:
    """Compute portfolio-level Greeks per book.

    Parameters
    ----------
    positions : list of Position
    market_data : MarketDataStore with current market data
    registry : ModelRegistry to look up pricing models
    model_name : which model to use for pricing (default: black_scholes)

    Returns
    -------
    Dict mapping book name to aggregated PortfolioGreeks.
    """
    model = registry.get(model_name)
    if model is None:
        raise ValueError(f"Model '{model_name}' not found in registry")

    greeks_by_book: Dict[str, PortfolioGreeks] = {}

    for pos in positions:
        pricing_input = _build_pricing_input(pos, market_data)
        if pricing_input is None:
            continue

        try:
            model.validate_input(pricing_input)
            output = model.price(pricing_input)
        except (ValueError, ZeroDivisionError):
            continue

        qty = pos.quantity
        book = pos.book

        if book not in greeks_by_book:
            greeks_by_book[book] = PortfolioGreeks()

        pg = greeks_by_book[book]
        pg.delta += (output.delta or 0.0) * qty
        pg.gamma += (output.gamma or 0.0) * qty
        pg.vega += (output.vega or 0.0) * qty
        pg.theta += (output.theta or 0.0) * qty
        pg.rho += (output.rho or 0.0) * qty

    return greeks_by_book
