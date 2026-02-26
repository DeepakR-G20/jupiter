"""P&L computation for positions and portfolios."""

from dataclasses import dataclass
from typing import Dict, List, Optional

from ..domain.market_data import MarketDataStore
from ..domain.position import Position


@dataclass
class PnLResult:
    """P&L result for a single position."""

    position_id: str
    unrealized_pnl: float
    quantity: float
    entry_price: float
    current_price: float


def position_pnl(position: Position, current_price: float, entry_price: float) -> float:
    """Compute unrealized P&L for a single position.

    Parameters
    ----------
    position : the Position
    current_price : current market price
    entry_price : price at which position was entered

    Returns
    -------
    Unrealized P&L as a float.
    """
    return position.quantity * (current_price - entry_price)


def portfolio_pnl(
    positions: List[Position],
    market_data: MarketDataStore,
) -> Dict[str, PnLResult]:
    """Compute total unrealized P&L across a portfolio of positions.

    Parameters
    ----------
    positions : list of Position objects
    market_data : MarketDataStore with current spot prices

    Returns
    -------
    Dict mapping position_id to PnLResult.
    """
    results: Dict[str, PnLResult] = {}

    for pos in positions:
        md = market_data.get(pos.instrument_id)
        if md is None:
            continue

        current_price = md.spot
        pnl = position_pnl(pos, current_price, pos.entry_price)

        results[pos.position_id] = PnLResult(
            position_id=pos.position_id,
            unrealized_pnl=pnl,
            quantity=pos.quantity,
            entry_price=pos.entry_price,
            current_price=current_price,
        )

    return results


def total_pnl(pnl_results: Dict[str, PnLResult]) -> float:
    """Sum up total unrealized P&L from individual results."""
    return sum(r.unrealized_pnl for r in pnl_results.values())
