"""Stress testing for portfolio risk analysis."""

from dataclasses import dataclass
from typing import Dict, List, Optional

from ..domain.market_data import MarketData, MarketDataStore
from ..domain.position import Position
from ..models.base import PricingInput
from ..models.registry import ModelRegistry
from .greeks import _build_pricing_input


@dataclass
class StressResult:
    """Result of a stress test at a particular shock level."""

    shock: float
    pnl: float
    positions_priced: int


def spot_stress(
    positions: List[Position],
    market_data: MarketDataStore,
    spot_shocks: List[float],
    registry: ModelRegistry,
    model_name: str = "black_scholes",
) -> List[StressResult]:
    """Compute stressed P&L under spot price shocks.

    Parameters
    ----------
    positions : list of Position objects
    market_data : current market data
    spot_shocks : list of shock multipliers (e.g. [0.9, 0.95, 1.0, 1.05, 1.1])
    registry : model registry
    model_name : model to use for repricing

    Returns
    -------
    List of StressResult, one per shock level.
    """
    model = registry.get(model_name)
    if model is None:
        raise ValueError(f"Model '{model_name}' not found in registry")

    # Compute base prices
    base_prices: Dict[str, float] = {}
    for pos in positions:
        inp = _build_pricing_input(pos, market_data)
        if inp is None:
            continue
        try:
            model.validate_input(inp)
            out = model.price(inp)
            base_prices[pos.position_id] = out.price
        except (ValueError, ZeroDivisionError):
            continue

    results: List[StressResult] = []
    for shock in spot_shocks:
        total_pnl = 0.0
        count = 0
        for pos in positions:
            md = market_data.get(pos.instrument_id)
            if md is None or pos.position_id not in base_prices:
                continue

            # Create shocked market data
            shocked_md = MarketDataStore()
            shocked_md.set(MarketData(
                instrument_id=md.instrument_id,
                spot=md.spot * shock,
                risk_free_rate=md.risk_free_rate,
                dividend_yield=md.dividend_yield,
                volatility=md.volatility,
            ))

            inp = _build_pricing_input(pos, shocked_md)
            if inp is None:
                continue

            try:
                model.validate_input(inp)
                out = model.price(inp)
                pnl = (out.price - base_prices[pos.position_id]) * pos.quantity
                total_pnl += pnl
                count += 1
            except (ValueError, ZeroDivisionError):
                continue

        results.append(StressResult(shock=shock, pnl=total_pnl, positions_priced=count))

    return results


def vol_stress(
    positions: List[Position],
    market_data: MarketDataStore,
    vol_shocks: List[float],
    registry: ModelRegistry,
    model_name: str = "black_scholes",
) -> List[StressResult]:
    """Compute stressed P&L under volatility shocks.

    Parameters
    ----------
    positions : list of Position objects
    market_data : current market data
    vol_shocks : list of additive vol shocks (e.g. [-0.10, -0.05, 0, 0.05, 0.10])
    registry : model registry
    model_name : model to use for repricing

    Returns
    -------
    List of StressResult, one per shock level.
    """
    model = registry.get(model_name)
    if model is None:
        raise ValueError(f"Model '{model_name}' not found in registry")

    # Compute base prices
    base_prices: Dict[str, float] = {}
    for pos in positions:
        inp = _build_pricing_input(pos, market_data)
        if inp is None:
            continue
        try:
            model.validate_input(inp)
            out = model.price(inp)
            base_prices[pos.position_id] = out.price
        except (ValueError, ZeroDivisionError):
            continue

    results: List[StressResult] = []
    for shock in vol_shocks:
        total_pnl = 0.0
        count = 0
        for pos in positions:
            md = market_data.get(pos.instrument_id)
            if md is None or pos.position_id not in base_prices:
                continue

            new_vol = md.volatility + shock
            if new_vol <= 0:
                continue

            shocked_md = MarketDataStore()
            shocked_md.set(MarketData(
                instrument_id=md.instrument_id,
                spot=md.spot,
                risk_free_rate=md.risk_free_rate,
                dividend_yield=md.dividend_yield,
                volatility=new_vol,
            ))

            inp = _build_pricing_input(pos, shocked_md)
            if inp is None:
                continue

            try:
                model.validate_input(inp)
                out = model.price(inp)
                pnl = (out.price - base_prices[pos.position_id]) * pos.quantity
                total_pnl += pnl
                count += 1
            except (ValueError, ZeroDivisionError):
                continue

        results.append(StressResult(shock=shock, pnl=total_pnl, positions_priced=count))

    return results
