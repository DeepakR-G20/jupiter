"""Monte Carlo Value at Risk (VaR) and Expected Shortfall (CVaR) computation.

Simulates correlated or independent GBM paths for each underlying in a
portfolio, reprices every position under each scenario, and computes VaR /
CVaR at configurable confidence levels.
"""

import logging
from dataclasses import dataclass, field
from typing import Dict, List, Optional

import numpy as np

from risk_engine.domain.market_data import MarketData, MarketDataStore
from risk_engine.domain.position import Position
from risk_engine.models.base import PricingInput
from risk_engine.models.registry import ModelRegistry

logger = logging.getLogger(__name__)

_DEFAULT_NUM_SIMULATIONS = 10_000
_DEFAULT_HORIZON_DAYS = 10
_TRADING_DAYS_PER_YEAR = 252.0


# ------------------------------------------------------------------
# Result dataclass
# ------------------------------------------------------------------

@dataclass
class MonteCarloVaRResult:
    """Output of the Monte Carlo VaR computation."""

    var_95: float
    var_99: float
    cvar_95: float
    cvar_99: float
    num_simulations: int
    portfolio_scenarios: np.ndarray  # array of simulated P&L values


# ------------------------------------------------------------------
# Public API
# ------------------------------------------------------------------

def compute_mc_var(
    positions: List[Position],
    market_data_store: MarketDataStore,
    model_registry: ModelRegistry,
    num_simulations: int = _DEFAULT_NUM_SIMULATIONS,
    horizon_days: int = _DEFAULT_HORIZON_DAYS,
    correlation_matrix: Optional[np.ndarray] = None,
    seed: Optional[int] = None,
) -> MonteCarloVaRResult:
    """Compute Monte Carlo VaR and CVaR for a portfolio.

    Parameters
    ----------
    positions:
        List of portfolio positions to include.
    market_data_store:
        Market data for each underlying instrument.
    model_registry:
        Registry of pricing models (must contain ``monte_carlo`` or a model
        that can price the instrument types in the portfolio).
    num_simulations:
        Number of Monte Carlo scenarios to generate (default 10 000).
    horizon_days:
        Risk horizon in trading days (default 10).
    correlation_matrix:
        Optional correlation matrix (N x N numpy array, where N is the number
        of *distinct underlyings*).  Rows / columns correspond to underlyings
        in the order they are first encountered in ``positions``.  If ``None``,
        returns are simulated independently.
    seed:
        Random seed for reproducibility.

    Returns
    -------
    MonteCarloVaRResult with VaR/CVaR at 95% and 99% confidence levels, plus
    the full array of simulated portfolio P&L values.
    """
    if not positions:
        return MonteCarloVaRResult(
            var_95=0.0,
            var_99=0.0,
            cvar_95=0.0,
            cvar_99=0.0,
            num_simulations=num_simulations,
            portfolio_scenarios=np.zeros(num_simulations),
        )

    # ---- 1. Identify distinct underlyings and gather market data ----
    underlying_ids: List[str] = []
    underlying_index: Dict[str, int] = {}
    underlying_md: List[MarketData] = []

    for pos in positions:
        if pos.instrument_id not in underlying_index:
            md = market_data_store.get(pos.instrument_id)
            if md is None:
                logger.warning(
                    "No market data for instrument %s (position %s) -- skipping",
                    pos.instrument_id,
                    pos.position_id,
                )
                continue
            underlying_index[pos.instrument_id] = len(underlying_ids)
            underlying_ids.append(pos.instrument_id)
            underlying_md.append(md)

    n_underlyings = len(underlying_ids)
    if n_underlyings == 0:
        return MonteCarloVaRResult(
            var_95=0.0,
            var_99=0.0,
            cvar_95=0.0,
            cvar_99=0.0,
            num_simulations=num_simulations,
            portfolio_scenarios=np.zeros(num_simulations),
        )

    # ---- 2. Simulate correlated (or independent) GBM returns --------
    horizon_years = horizon_days / _TRADING_DAYS_PER_YEAR

    simulated_spots = _simulate_spots(
        underlying_md=underlying_md,
        horizon_years=horizon_years,
        num_simulations=num_simulations,
        correlation_matrix=correlation_matrix,
        seed=seed,
    )
    # simulated_spots: shape (num_simulations, n_underlyings)

    # ---- 3. Compute base (current) portfolio value -------------------
    base_values = _price_portfolio(
        positions=positions,
        underlying_index=underlying_index,
        underlying_md=underlying_md,
        spot_overrides=None,
        horizon_years=0.0,
        model_registry=model_registry,
    )
    base_portfolio_value = float(np.sum(base_values))

    # ---- 4. Reprice under each scenario and compute P&L --------------
    portfolio_scenarios = np.empty(num_simulations)

    for sim_idx in range(num_simulations):
        spot_overrides: Dict[int, float] = {
            j: float(simulated_spots[sim_idx, j]) for j in range(n_underlyings)
        }
        scenario_values = _price_portfolio(
            positions=positions,
            underlying_index=underlying_index,
            underlying_md=underlying_md,
            spot_overrides=spot_overrides,
            horizon_years=horizon_years,
            model_registry=model_registry,
        )
        portfolio_scenarios[sim_idx] = float(np.sum(scenario_values)) - base_portfolio_value

    # ---- 5. Compute VaR and CVaR -------------------------------------
    var_95 = _compute_var(portfolio_scenarios, 0.95)
    var_99 = _compute_var(portfolio_scenarios, 0.99)
    cvar_95 = _compute_cvar(portfolio_scenarios, 0.95)
    cvar_99 = _compute_cvar(portfolio_scenarios, 0.99)

    return MonteCarloVaRResult(
        var_95=var_95,
        var_99=var_99,
        cvar_95=cvar_95,
        cvar_99=cvar_99,
        num_simulations=num_simulations,
        portfolio_scenarios=portfolio_scenarios,
    )


# ------------------------------------------------------------------
# Internal helpers
# ------------------------------------------------------------------

def _simulate_spots(
    underlying_md: List[MarketData],
    horizon_years: float,
    num_simulations: int,
    correlation_matrix: Optional[np.ndarray],
    seed: Optional[int],
) -> np.ndarray:
    """Simulate terminal spot prices for all underlyings.

    Returns an array of shape ``(num_simulations, n_underlyings)``.
    """
    n = len(underlying_md)
    rng = np.random.default_rng(seed)

    # Draw independent standard normals: (num_simulations, n_underlyings)
    z = rng.standard_normal((num_simulations, n))

    # Apply correlation via Cholesky decomposition if provided
    if correlation_matrix is not None:
        if correlation_matrix.shape != (n, n):
            raise ValueError(
                f"Correlation matrix shape {correlation_matrix.shape} does not "
                f"match number of underlyings ({n})"
            )
        L = np.linalg.cholesky(correlation_matrix)
        z = z @ L.T  # correlate the draws

    # GBM terminal prices for each underlying
    spots = np.empty_like(z)
    sqrt_T = np.sqrt(horizon_years)

    for j, md in enumerate(underlying_md):
        r = md.risk_free_rate
        q = md.dividend_yield
        sigma = md.volatility
        drift = (r - q - 0.5 * sigma * sigma) * horizon_years
        diffusion = sigma * sqrt_T * z[:, j]
        spots[:, j] = md.spot * np.exp(drift + diffusion)

    return spots


def _price_portfolio(
    positions: List[Position],
    underlying_index: Dict[str, int],
    underlying_md: List[MarketData],
    spot_overrides: Optional[Dict[int, float]],
    horizon_years: float,
    model_registry: ModelRegistry,
) -> np.ndarray:
    """Price every position and return an array of position values.

    Parameters
    ----------
    spot_overrides:
        If provided, maps underlying index -> simulated spot.  Used for
        scenario repricing.  ``None`` means use current market data spots.
    horizon_years:
        Time elapsed in the scenario.  Subtracted from each position's
        ``expiry_years`` to get the residual time to expiry.
    """
    values = np.zeros(len(positions))

    for i, pos in enumerate(positions):
        if pos.instrument_id not in underlying_index:
            continue  # no market data -- skip

        idx = underlying_index[pos.instrument_id]
        md = underlying_md[idx]

        spot = md.spot if spot_overrides is None else spot_overrides[idx]

        # Determine instrument pricing approach
        if pos.instrument_type == "european_option":
            strike = pos.strike if pos.strike is not None else spot
            expiry = pos.expiry_years if pos.expiry_years is not None else 0.0
            remaining_expiry = max(expiry - horizon_years, 0.0)

            # Choose the best available model
            model = model_registry.get("monte_carlo") or model_registry.get("black_scholes")
            if model is None:
                logger.warning("No suitable model found for european_option pricing")
                continue

            pricing_input = PricingInput(
                instrument_type=pos.instrument_type,
                option_type=pos.option_type,
                spot=spot,
                strike=strike,
                time_to_expiry=remaining_expiry,
                risk_free_rate=md.risk_free_rate,
                dividend_yield=md.dividend_yield,
                volatility=md.volatility,
                notional=pos.notional,
                extra={"num_paths": 10_000, "seed": 42},
            )

            output = model.price(pricing_input)
            values[i] = output.price * pos.quantity

        elif pos.instrument_type in ("spot", "future", "forward"):
            # Linear instrument: value = quantity * spot
            values[i] = pos.quantity * spot

        else:
            # Fallback: attempt to price via a registered model
            model = model_registry.get("monte_carlo") or model_registry.get("black_scholes")
            if model is None:
                logger.warning(
                    "No model available for instrument type %s", pos.instrument_type
                )
                continue

            strike = pos.strike if pos.strike is not None else spot
            expiry = pos.expiry_years if pos.expiry_years is not None else 0.0
            remaining_expiry = max(expiry - horizon_years, 0.0)

            pricing_input = PricingInput(
                instrument_type=pos.instrument_type,
                option_type=pos.option_type,
                spot=spot,
                strike=strike,
                time_to_expiry=remaining_expiry,
                risk_free_rate=md.risk_free_rate,
                dividend_yield=md.dividend_yield,
                volatility=md.volatility,
                notional=pos.notional,
                extra={"num_paths": 10_000, "seed": 42},
            )
            output = model.price(pricing_input)
            values[i] = output.price * pos.quantity

    return values


def _compute_var(pnl: np.ndarray, confidence: float) -> float:
    """Compute VaR at the given confidence level.

    VaR is defined as the negative of the (1 - confidence) percentile of the
    P&L distribution, returned as a positive number representing potential loss.
    """
    quantile = float(np.percentile(pnl, (1.0 - confidence) * 100.0))
    return max(-quantile, 0.0)


def _compute_cvar(pnl: np.ndarray, confidence: float) -> float:
    """Compute Conditional VaR (Expected Shortfall) at the given confidence.

    CVaR is the average loss in the worst (1 - confidence) fraction of
    scenarios, returned as a positive number.
    """
    threshold = float(np.percentile(pnl, (1.0 - confidence) * 100.0))
    tail = pnl[pnl <= threshold]
    if len(tail) == 0:
        return max(-threshold, 0.0)
    return max(-float(np.mean(tail)), 0.0)
