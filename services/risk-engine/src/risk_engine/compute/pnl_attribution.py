"""P&L attribution: decompose portfolio P&L into Greek components.

This module breaks down the change in portfolio value between two market-data
snapshots into the contribution from each risk factor (delta, gamma, vega,
theta, rho) and an unexplained residual.

Attribution formulas (per unit of notional-scaled position):
    Delta P&L     = delta * dS
    Gamma P&L     = 0.5 * gamma * dS^2
    Vega  P&L     = vega * dVol       (vega already per 1% vol; dVol in pct pts)
    Theta P&L     = theta * dt        (theta already daily; dt in days)
    Rho   P&L     = rho * dR          (rho already per 1% rate; dR in pct pts)
    Unexplained   = Actual P&L - sum(explained components)

All Greeks are taken from the *previous* market-data snapshot so that the
attribution explains how the old risk profile generated today's P&L.
"""

from dataclasses import dataclass, field
from typing import Dict, List, Optional

from ..domain.market_data import MarketDataStore
from ..domain.position import Position
from ..models.base import PricingInput, PricingOutput
from ..models.registry import ModelRegistry
from .greeks import _build_pricing_input


# ---------------------------------------------------------------------------
# Data classes
# ---------------------------------------------------------------------------

@dataclass
class PositionAttribution:
    """P&L attribution for a single position.

    Each ``*_pnl`` field represents the P&L component attributable to the
    corresponding risk factor, scaled by position quantity.  ``unexplained_pnl``
    captures higher-order effects, cross-gamma, and any model error.

    The ``*_change`` fields record the raw market-data moves used in the
    decomposition so that downstream consumers can audit the attribution.
    """

    position_id: str
    instrument_id: str
    book: str
    total_pnl: float
    delta_pnl: float
    gamma_pnl: float
    vega_pnl: float
    theta_pnl: float
    rho_pnl: float
    unexplained_pnl: float
    # Input changes used in the attribution
    spot_change: float
    vol_change: float      # in percentage-point terms (e.g. +2.0 means +2%)
    rate_change: float     # in percentage-point terms
    time_change: float     # in calendar days


@dataclass
class BookAttribution:
    """Aggregated P&L attribution for a trading book.

    ``positions`` contains the per-position detail; the top-level fields are
    simple sums across those positions.
    """

    book: str
    total_pnl: float
    delta_pnl: float
    gamma_pnl: float
    vega_pnl: float
    theta_pnl: float
    rho_pnl: float
    unexplained_pnl: float
    positions: List[PositionAttribution] = field(default_factory=list)


# ---------------------------------------------------------------------------
# Single-position attribution
# ---------------------------------------------------------------------------

def attribute_position_pnl(
    position: Position,
    prev_market_data: MarketDataStore,
    curr_market_data: MarketDataStore,
    registry: ModelRegistry,
    model_name: str = "black_scholes",
    dt_days: float = 1.0,
) -> Optional[PositionAttribution]:
    """Compute P&L attribution for a single position.

    Parameters
    ----------
    position:
        The position to attribute.
    prev_market_data:
        Market data snapshot at the start of the period (T-1).
    curr_market_data:
        Market data snapshot at the end of the period (T).
    registry:
        Model registry used to look up the pricing model.
    model_name:
        Name of the pricing model to use (default ``"black_scholes"``).
    dt_days:
        Elapsed calendar days between the two snapshots (default ``1.0``).

    Returns
    -------
    PositionAttribution if the position can be priced under both market-data
    snapshots, otherwise ``None`` (e.g. missing market data or pricing error).
    """
    model = registry.get(model_name)
    if model is None:
        return None

    # ------------------------------------------------------------------
    # 1. Build pricing inputs for the previous snapshot
    # ------------------------------------------------------------------
    prev_input = _build_pricing_input(position, prev_market_data)
    if prev_input is None:
        return None

    # ------------------------------------------------------------------
    # 2. Build pricing inputs for the current snapshot
    # ------------------------------------------------------------------
    curr_input = _build_pricing_input(position, curr_market_data)
    if curr_input is None:
        return None

    # Adjust time-to-expiry on the current input to reflect time decay.
    # _build_pricing_input uses the position's stored expiry_years for both
    # snapshots, so we subtract the elapsed time for the current reprice.
    curr_input.time_to_expiry = max(prev_input.time_to_expiry - dt_days / 365.0, 0.0)

    # ------------------------------------------------------------------
    # 3. Price under both snapshots
    # ------------------------------------------------------------------
    try:
        model.validate_input(prev_input)
        prev_output: PricingOutput = model.price(prev_input)
    except (ValueError, ZeroDivisionError):
        return None

    try:
        model.validate_input(curr_input)
        curr_output: PricingOutput = model.price(curr_input)
    except (ValueError, ZeroDivisionError):
        return None

    # ------------------------------------------------------------------
    # 4. Compute actual P&L (per-unit price change * quantity)
    # ------------------------------------------------------------------
    qty = position.quantity
    actual_pnl = (curr_output.price - prev_output.price) * qty

    # ------------------------------------------------------------------
    # 5. Compute market-data changes
    # ------------------------------------------------------------------
    prev_md = prev_market_data.get(position.instrument_id)
    curr_md = curr_market_data.get(position.instrument_id)
    # We already verified these are non-None via _build_pricing_input above.
    assert prev_md is not None and curr_md is not None

    dS = curr_md.spot - prev_md.spot                          # absolute spot change
    dVol_pct = (curr_md.volatility - prev_md.volatility) * 100.0  # pct-point vol change
    dR_pct = (curr_md.risk_free_rate - prev_md.risk_free_rate) * 100.0  # pct-point rate change

    # ------------------------------------------------------------------
    # 6. Decompose into Greek components (scaled by quantity)
    # ------------------------------------------------------------------
    delta = prev_output.delta or 0.0
    gamma = prev_output.gamma or 0.0
    vega = prev_output.vega or 0.0
    theta = prev_output.theta or 0.0
    rho = prev_output.rho or 0.0

    delta_pnl = delta * dS * qty
    gamma_pnl = 0.5 * gamma * dS * dS * qty
    vega_pnl = vega * dVol_pct * qty
    theta_pnl = theta * dt_days * qty
    rho_pnl = rho * dR_pct * qty

    explained = delta_pnl + gamma_pnl + vega_pnl + theta_pnl + rho_pnl
    unexplained_pnl = actual_pnl - explained

    return PositionAttribution(
        position_id=position.position_id,
        instrument_id=position.instrument_id,
        book=position.book,
        total_pnl=actual_pnl,
        delta_pnl=delta_pnl,
        gamma_pnl=gamma_pnl,
        vega_pnl=vega_pnl,
        theta_pnl=theta_pnl,
        rho_pnl=rho_pnl,
        unexplained_pnl=unexplained_pnl,
        spot_change=dS,
        vol_change=dVol_pct,
        rate_change=dR_pct,
        time_change=dt_days,
    )


# ---------------------------------------------------------------------------
# Portfolio-level attribution (grouped by book)
# ---------------------------------------------------------------------------

def attribute_portfolio_pnl(
    positions: List[Position],
    prev_market_data: MarketDataStore,
    curr_market_data: MarketDataStore,
    registry: ModelRegistry,
    model_name: str = "black_scholes",
    dt_days: float = 1.0,
) -> Dict[str, BookAttribution]:
    """Compute P&L attribution for all positions, grouped by book.

    Positions that cannot be attributed (missing market data, pricing errors)
    are silently skipped -- the same resilience strategy used by
    :func:`~risk_engine.compute.greeks.aggregate_greeks`.

    Parameters
    ----------
    positions:
        Full list of portfolio positions.
    prev_market_data:
        Market data snapshot at the start of the period (T-1).
    curr_market_data:
        Market data snapshot at the end of the period (T).
    registry:
        Model registry used to look up the pricing model.
    model_name:
        Name of the pricing model to use (default ``"black_scholes"``).
    dt_days:
        Elapsed calendar days between the two snapshots (default ``1.0``).

    Returns
    -------
    Dict mapping book name to :class:`BookAttribution`.  Each book entry
    contains an aggregated attribution and the per-position detail list.
    """
    books: Dict[str, BookAttribution] = {}

    for pos in positions:
        attrib = attribute_position_pnl(
            position=pos,
            prev_market_data=prev_market_data,
            curr_market_data=curr_market_data,
            registry=registry,
            model_name=model_name,
            dt_days=dt_days,
        )
        if attrib is None:
            continue

        book_name = pos.book

        if book_name not in books:
            books[book_name] = BookAttribution(
                book=book_name,
                total_pnl=0.0,
                delta_pnl=0.0,
                gamma_pnl=0.0,
                vega_pnl=0.0,
                theta_pnl=0.0,
                rho_pnl=0.0,
                unexplained_pnl=0.0,
            )

        ba = books[book_name]
        ba.total_pnl += attrib.total_pnl
        ba.delta_pnl += attrib.delta_pnl
        ba.gamma_pnl += attrib.gamma_pnl
        ba.vega_pnl += attrib.vega_pnl
        ba.theta_pnl += attrib.theta_pnl
        ba.rho_pnl += attrib.rho_pnl
        ba.unexplained_pnl += attrib.unexplained_pnl
        ba.positions.append(attrib)

    return books
