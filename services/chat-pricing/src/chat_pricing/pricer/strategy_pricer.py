"""Multi-leg strategy pricer for the Jupiter Chat Pricing service.

Prices each leg of a multi-leg option strategy using Black-Scholes,
aggregates Greeks, computes max profit/loss for defined-risk strategies,
finds breakeven points numerically, and generates payoff data for charting.
"""

import logging
import math
from dataclasses import dataclass, field
from typing import List, Optional

from ..parser.strategies import ParsedStrategy, StrategyLeg

logger = logging.getLogger(__name__)


# ---------------------------------------------------------------------------
# Black-Scholes helpers (local copies from pricing_bridge for independence)
# ---------------------------------------------------------------------------


def _norm_cdf(x: float) -> float:
    """Standard normal cumulative distribution function."""
    return 0.5 * (1.0 + math.erf(x / math.sqrt(2.0)))


def _norm_pdf(x: float) -> float:
    """Standard normal probability density function."""
    return math.exp(-0.5 * x * x) / math.sqrt(2.0 * math.pi)


def _bs_price_and_greeks(
    spot: float,
    strike: float,
    time_to_expiry: float,
    vol: float,
    rate: float,
    div_yield: float,
    option_type: str,
) -> dict:
    """Compute Black-Scholes price and Greeks for a single European option.

    Incorporates a continuous dividend yield (``div_yield``) via the
    Merton extension: replace ``spot`` with ``spot * exp(-q * T)`` in the
    standard formulae.

    Args:
        spot: Current price of the underlying.
        strike: Strike price.
        time_to_expiry: Time to expiry in years (must be > 0).
        vol: Annualized volatility.
        rate: Risk-free rate (continuous, annualized).
        div_yield: Continuous dividend yield.
        option_type: "call" or "put".

    Returns:
        Dict with keys: price, delta, gamma, vega, theta.
    """
    if time_to_expiry <= 0:
        if option_type == "call":
            intrinsic = max(spot - strike, 0.0)
            delta_val = 1.0 if spot > strike else 0.0
        else:
            intrinsic = max(strike - spot, 0.0)
            delta_val = -1.0 if spot < strike else 0.0
        return {
            "price": intrinsic,
            "delta": delta_val,
            "gamma": 0.0,
            "vega": 0.0,
            "theta": 0.0,
        }

    t = time_to_expiry
    sqrt_t = math.sqrt(t)
    fwd = spot * math.exp((rate - div_yield) * t)

    d1 = (math.log(spot / strike) + (rate - div_yield + 0.5 * vol * vol) * t) / (
        vol * sqrt_t
    )
    d2 = d1 - vol * sqrt_t

    discount = math.exp(-rate * t)
    div_discount = math.exp(-div_yield * t)

    if option_type == "call":
        price = spot * div_discount * _norm_cdf(d1) - strike * discount * _norm_cdf(d2)
        delta_val = div_discount * _norm_cdf(d1)
        theta_val = (
            -(spot * div_discount * _norm_pdf(d1) * vol) / (2.0 * sqrt_t)
            - rate * strike * discount * _norm_cdf(d2)
            + div_yield * spot * div_discount * _norm_cdf(d1)
        ) / 365.0
    else:
        price = strike * discount * _norm_cdf(-d2) - spot * div_discount * _norm_cdf(-d1)
        delta_val = div_discount * (_norm_cdf(d1) - 1.0)
        theta_val = (
            -(spot * div_discount * _norm_pdf(d1) * vol) / (2.0 * sqrt_t)
            + rate * strike * discount * _norm_cdf(-d2)
            - div_yield * spot * div_discount * _norm_cdf(-d1)
        ) / 365.0

    gamma_val = div_discount * _norm_pdf(d1) / (spot * vol * sqrt_t)
    vega_val = spot * div_discount * _norm_pdf(d1) * sqrt_t / 100.0

    return {
        "price": price,
        "delta": delta_val,
        "gamma": gamma_val,
        "vega": vega_val,
        "theta": theta_val,
    }


def _option_payoff_at_expiry(spot: float, strike: float, option_type: str) -> float:
    """Compute the intrinsic payoff of a single option at expiry."""
    if option_type == "call":
        return max(spot - strike, 0.0)
    else:
        return max(strike - spot, 0.0)


def _tenor_to_years(tenor: Optional[str]) -> float:
    """Convert a tenor string to years. Mirrors pricing_bridge._tenor_to_years."""
    if not tenor:
        raise ValueError("No tenor provided")
    tenor = tenor.strip().upper()
    if tenor.endswith("D"):
        return float(tenor[:-1]) / 365.0
    elif tenor.endswith("W"):
        return float(tenor[:-1]) * 7.0 / 365.0
    elif tenor.endswith("M"):
        return float(tenor[:-1]) / 12.0
    elif tenor.endswith("Y"):
        return float(tenor[:-1])
    else:
        raise ValueError(f"Cannot parse tenor: {tenor}")


# ---------------------------------------------------------------------------
# Result data classes
# ---------------------------------------------------------------------------


@dataclass
class LegPricingResult:
    """Pricing result for a single leg of a strategy.

    Attributes:
        leg: The StrategyLeg that was priced.
        price: The premium for this leg (positive = pay, negative = receive).
        delta: Position delta for this leg.
        gamma: Position gamma for this leg.
        vega: Position vega for this leg.
        theta: Position theta for this leg.
    """

    leg: StrategyLeg
    price: float
    delta: float
    gamma: float
    vega: float
    theta: float


@dataclass
class StrategyPricingResult:
    """Aggregate pricing result for a multi-leg strategy.

    Attributes:
        strategy_name: Canonical strategy name.
        total_price: Net premium (positive = pay, negative = receive).
        total_delta: Net delta of the strategy.
        total_gamma: Net gamma.
        total_vega: Net vega.
        total_theta: Net theta.
        max_profit: Maximum profit for defined-risk strategies, or None.
        max_loss: Maximum loss for defined-risk strategies, or None.
        breakeven_points: Spot levels where the strategy P&L is zero at expiry.
        legs: Per-leg pricing results.
        payoff_data: List of dicts ``{"spot": x, "pnl": y}`` for charting.
    """

    strategy_name: str
    total_price: float
    total_delta: float
    total_gamma: float
    total_vega: float
    total_theta: float
    max_profit: Optional[float] = None
    max_loss: Optional[float] = None
    breakeven_points: List[float] = field(default_factory=list)
    legs: List[LegPricingResult] = field(default_factory=list)
    payoff_data: List[dict] = field(default_factory=list)

    def to_dict(self) -> dict:
        """Serialise to a plain dictionary for JSON responses."""
        return {
            "strategy_name": self.strategy_name,
            "total_price": self.total_price,
            "total_delta": self.total_delta,
            "total_gamma": self.total_gamma,
            "total_vega": self.total_vega,
            "total_theta": self.total_theta,
            "max_profit": self.max_profit,
            "max_loss": self.max_loss,
            "breakeven_points": self.breakeven_points,
            "legs": [
                {
                    "direction": lr.leg.direction,
                    "option_type": lr.leg.option_type,
                    "strike": lr.leg.strike,
                    "quantity_ratio": lr.leg.quantity_ratio,
                    "price": lr.price,
                    "delta": lr.delta,
                    "gamma": lr.gamma,
                    "vega": lr.vega,
                    "theta": lr.theta,
                }
                for lr in self.legs
            ],
            "payoff_data": self.payoff_data,
        }


# ---------------------------------------------------------------------------
# Strategy pricing
# ---------------------------------------------------------------------------


def price_strategy(
    strategy: ParsedStrategy,
    spot: float,
    vol: float,
    rate: float,
    div_yield: float = 0.0,
) -> StrategyPricingResult:
    """Price a multi-leg strategy using Black-Scholes.

    Each leg is priced individually, and the results are aggregated to
    produce net Greeks, breakeven points, max profit/loss (where
    calculable), and a payoff curve for frontend charting.

    Args:
        strategy: The ParsedStrategy to price.
        spot: Current spot price of the underlying.
        vol: Annualized implied volatility.
        rate: Risk-free interest rate (continuous, annualized).
        div_yield: Continuous dividend yield (default 0.0).

    Returns:
        A StrategyPricingResult with full analytics.

    Raises:
        ValueError: If the strategy has no expiry information.
    """
    # Determine time to expiry
    if strategy.expiry_tenor:
        t = _tenor_to_years(strategy.expiry_tenor)
    elif strategy.expiry_date:
        # Phase 1: require tenor. Date-based would need a calendar.
        raise ValueError(
            "Date-based expiry not yet supported for strategy pricing. "
            "Use a tenor (e.g. 3M)."
        )
    else:
        raise ValueError("Strategy requires expiry_tenor or expiry_date.")

    notional = strategy.notional

    # ------------------------------------------------------------------
    # Price each leg
    # ------------------------------------------------------------------
    leg_results: List[LegPricingResult] = []
    total_price = 0.0
    total_delta = 0.0
    total_gamma = 0.0
    total_vega = 0.0
    total_theta = 0.0

    for leg in strategy.legs:
        bs = _bs_price_and_greeks(
            spot=spot,
            strike=leg.strike,
            time_to_expiry=t,
            vol=vol,
            rate=rate,
            div_yield=div_yield,
            option_type=leg.option_type,
        )

        # Sign: +1 for buy, -1 for sell
        sign = 1.0 if leg.direction == "buy" else -1.0
        abs_ratio = abs(leg.quantity_ratio)

        leg_price = sign * bs["price"] * abs_ratio * notional
        leg_delta = sign * bs["delta"] * abs_ratio * notional
        leg_gamma = abs_ratio * bs["gamma"] * notional  # gamma is always positive
        leg_vega = sign * bs["vega"] * abs_ratio * notional
        leg_theta = sign * bs["theta"] * abs_ratio * notional

        lr = LegPricingResult(
            leg=leg,
            price=round(leg_price, 6),
            delta=round(leg_delta, 6),
            gamma=round(leg_gamma, 6),
            vega=round(leg_vega, 6),
            theta=round(leg_theta, 6),
        )
        leg_results.append(lr)

        total_price += leg_price
        total_delta += leg_delta
        total_gamma += leg_gamma
        total_vega += leg_vega
        total_theta += leg_theta

    # ------------------------------------------------------------------
    # Payoff at expiry (100 data points from 0.5x to 1.5x spot)
    # ------------------------------------------------------------------
    payoff_data: List[dict] = []
    spot_low = spot * 0.5
    spot_high = spot * 1.5
    n_points = 100
    step = (spot_high - spot_low) / (n_points - 1) if n_points > 1 else 0.0

    # Net premium paid (positive = paid, so PnL offset is -premium)
    net_premium = total_price

    for i in range(n_points):
        s = spot_low + i * step
        pnl = -net_premium  # start with the cost basis
        for leg in strategy.legs:
            sign = 1.0 if leg.direction == "buy" else -1.0
            abs_ratio = abs(leg.quantity_ratio)
            payoff = _option_payoff_at_expiry(s, leg.strike, leg.option_type)
            pnl += sign * payoff * abs_ratio * notional
        payoff_data.append({"spot": round(s, 2), "pnl": round(pnl, 2)})

    # ------------------------------------------------------------------
    # Breakeven points (where payoff_data crosses zero)
    # ------------------------------------------------------------------
    breakevens: List[float] = []
    for i in range(1, len(payoff_data)):
        pnl_prev = payoff_data[i - 1]["pnl"]
        pnl_curr = payoff_data[i]["pnl"]
        if pnl_prev * pnl_curr < 0:
            # Linear interpolation to find the zero crossing
            s_prev = payoff_data[i - 1]["spot"]
            s_curr = payoff_data[i]["spot"]
            if abs(pnl_curr - pnl_prev) > 1e-12:
                s_zero = s_prev + (s_curr - s_prev) * (-pnl_prev) / (pnl_curr - pnl_prev)
                breakevens.append(round(s_zero, 2))

    # ------------------------------------------------------------------
    # Max profit / max loss for defined-risk strategies
    # ------------------------------------------------------------------
    pnl_values = [d["pnl"] for d in payoff_data]
    max_pnl = max(pnl_values) if pnl_values else None
    min_pnl = min(pnl_values) if pnl_values else None

    # Determine if strategy is defined-risk by checking if the payoff is
    # bounded.  Strategies with bounded max loss and max profit at the
    # extremes of the payoff range are considered defined-risk.
    max_profit: Optional[float] = None
    max_loss: Optional[float] = None

    if strategy.strategy_name in (
        "call_spread",
        "put_spread",
        "butterfly",
        "iron_condor",
    ):
        # These are defined-risk structures
        max_profit = round(max_pnl, 2) if max_pnl is not None else None
        max_loss = round(min_pnl, 2) if min_pnl is not None else None
    elif strategy.strategy_name in ("straddle", "strangle"):
        # Max loss is the premium paid (if buying), profit is theoretically
        # unlimited on the upside.  We report the max from our range.
        max_loss = round(min_pnl, 2) if min_pnl is not None else None
        max_profit = None  # unbounded
    elif strategy.strategy_name in ("collar", "risk_reversal"):
        # These have directional exposure; report observed range values
        max_profit = round(max_pnl, 2) if max_pnl is not None else None
        max_loss = round(min_pnl, 2) if min_pnl is not None else None

    return StrategyPricingResult(
        strategy_name=strategy.strategy_name,
        total_price=round(total_price, 6),
        total_delta=round(total_delta, 6),
        total_gamma=round(total_gamma, 6),
        total_vega=round(total_vega, 6),
        total_theta=round(total_theta, 6),
        max_profit=max_profit,
        max_loss=max_loss,
        breakeven_points=breakevens,
        legs=leg_results,
        payoff_data=payoff_data,
    )
