"""Bridge between parsed trade requests and the pricing/risk engine.

Phase 1: Uses a local Black-Scholes-Merton implementation for European options.
Future phases will call the Risk Engine via gRPC for full pricing support.
"""

import logging
import math
from typing import Optional

from ..parser.schema import ParsedTrade, PricingResult

logger = logging.getLogger(__name__)


# ---------------------------------------------------------------------------
# Local Black-Scholes-Merton implementation (Phase 1)
# ---------------------------------------------------------------------------

def _norm_cdf(x: float) -> float:
    """Standard normal cumulative distribution function.

    Uses the complementary error function for numerical stability.
    """
    return 0.5 * (1.0 + math.erf(x / math.sqrt(2.0)))


def _norm_pdf(x: float) -> float:
    """Standard normal probability density function."""
    return math.exp(-0.5 * x * x) / math.sqrt(2.0 * math.pi)


def _tenor_to_years(tenor: Optional[str]) -> float:
    """Convert a tenor string like '3M', '1Y', '2W', '1D' to years.

    Args:
        tenor: Tenor string. Supported suffixes: D (day), W (week), M (month), Y (year).

    Returns:
        Time in years as a float.

    Raises:
        ValueError: If the tenor string cannot be parsed.
    """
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


def black_scholes(
    spot: float,
    strike: float,
    time_to_expiry: float,
    vol: float,
    rate: float,
    option_type: str = "call",
) -> dict:
    """Compute Black-Scholes price and Greeks for a European option.

    Args:
        spot: Current price of the underlying.
        strike: Strike price of the option.
        time_to_expiry: Time to expiry in years (must be > 0).
        vol: Annualized volatility (e.g. 0.80 for 80%).
        rate: Risk-free interest rate (annualized, continuous).
        option_type: "call" or "put".

    Returns:
        Dictionary with keys: price, delta, gamma, vega, theta, rho.
    """
    if time_to_expiry <= 0:
        # At or past expiry: return intrinsic value
        if option_type == "call":
            intrinsic = max(spot - strike, 0.0)
            delta = 1.0 if spot > strike else 0.0
        else:
            intrinsic = max(strike - spot, 0.0)
            delta = -1.0 if spot < strike else 0.0
        return {
            "price": intrinsic,
            "delta": delta,
            "gamma": 0.0,
            "vega": 0.0,
            "theta": 0.0,
            "rho": 0.0,
        }

    sqrt_t = math.sqrt(time_to_expiry)
    d1 = (math.log(spot / strike) + (rate + 0.5 * vol * vol) * time_to_expiry) / (
        vol * sqrt_t
    )
    d2 = d1 - vol * sqrt_t

    discount = math.exp(-rate * time_to_expiry)

    if option_type == "call":
        price = spot * _norm_cdf(d1) - strike * discount * _norm_cdf(d2)
        delta = _norm_cdf(d1)
        rho = strike * time_to_expiry * discount * _norm_cdf(d2) / 100.0
        theta = (
            -(spot * _norm_pdf(d1) * vol) / (2.0 * sqrt_t)
            - rate * strike * discount * _norm_cdf(d2)
        ) / 365.0
    else:
        price = strike * discount * _norm_cdf(-d2) - spot * _norm_cdf(-d1)
        delta = _norm_cdf(d1) - 1.0
        rho = -strike * time_to_expiry * discount * _norm_cdf(-d2) / 100.0
        theta = (
            -(spot * _norm_pdf(d1) * vol) / (2.0 * sqrt_t)
            + rate * strike * discount * _norm_cdf(-d2)
        ) / 365.0

    gamma = _norm_pdf(d1) / (spot * vol * sqrt_t)
    # Vega per 1% move in vol
    vega = spot * _norm_pdf(d1) * sqrt_t / 100.0

    return {
        "price": price,
        "delta": delta,
        "gamma": gamma,
        "vega": vega,
        "theta": theta,
        "rho": rho,
    }


# ---------------------------------------------------------------------------
# Pricing Bridge
# ---------------------------------------------------------------------------

class PricingBridge:
    """Bridge between a ParsedTrade and the pricing engine.

    Phase 1 supports:
      - European options via local Black-Scholes
      - Futures / forwards / perpetuals return spot as price (placeholder)

    Phase 2+ will route to the Risk Engine gRPC service.
    """

    def price_parsed_trade(
        self,
        parsed: ParsedTrade,
        spot: float,
        vol: float = 0.80,
        rate: float = 0.05,
    ) -> PricingResult:
        """Convert a parsed trade to pricing input and compute price + Greeks.

        Args:
            parsed: The structured trade from the parser.
            spot: Current spot price of the underlying.
            vol: Annualized implied volatility (default 80% for crypto).
            rate: Risk-free rate (default 5%).

        Returns:
            PricingResult with price, Greeks, and metadata.
        """
        if parsed.instrument_type == "option":
            return self._price_option(parsed, spot, vol, rate)
        elif parsed.instrument_type in ("future", "forward"):
            return self._price_future(parsed, spot, rate)
        elif parsed.instrument_type == "perpetual":
            return self._price_perpetual(parsed, spot)
        elif parsed.instrument_type == "swap":
            return self._price_swap_placeholder(parsed, spot)
        else:
            logger.warning(
                "Unsupported instrument type: %s. Returning spot-based placeholder.",
                parsed.instrument_type,
            )
            return PricingResult(
                price=spot,
                spot_ref=spot,
                pricing_model="placeholder",
            )

    def _price_option(
        self, parsed: ParsedTrade, spot: float, vol: float, rate: float
    ) -> PricingResult:
        """Price a European option using Black-Scholes."""
        strike = parsed.strike
        if strike is None:
            raise ValueError("Strike is required for option pricing")

        option_type = parsed.option_type or "call"

        # Determine time to expiry
        if parsed.expiry_tenor:
            t = _tenor_to_years(parsed.expiry_tenor)
        elif parsed.expiry_date:
            # For Phase 1, require tenor. Date-based expiry needs a calendar.
            raise ValueError(
                "Date-based expiry not yet supported in Phase 1. Use a tenor (e.g. 3M)."
            )
        else:
            raise ValueError("Either expiry_tenor or expiry_date is required for options")

        greeks = black_scholes(
            spot=spot,
            strike=strike,
            time_to_expiry=t,
            vol=vol,
            rate=rate,
            option_type=option_type,
        )

        # Total premium = per-unit price * notional
        unit_price = greeks["price"]
        total_price = unit_price * parsed.notional

        sign = 1.0 if parsed.direction == "buy" else -1.0

        return PricingResult(
            price=round(total_price * sign, 6),
            delta=round(greeks["delta"] * parsed.notional * sign, 6),
            gamma=round(greeks["gamma"] * parsed.notional, 6),
            vega=round(greeks["vega"] * parsed.notional * sign, 6),
            theta=round(greeks["theta"] * parsed.notional * sign, 6),
            rho=round(greeks["rho"] * parsed.notional * sign, 6),
            implied_vol=vol,
            spot_ref=spot,
            pricing_model="black-scholes",
        )

    def _price_future(
        self, parsed: ParsedTrade, spot: float, rate: float
    ) -> PricingResult:
        """Price a future/forward using cost-of-carry model: F = S * e^(r*T)."""
        if parsed.expiry_tenor:
            t = _tenor_to_years(parsed.expiry_tenor)
        else:
            t = 0.25  # default to 3M

        futures_price = spot * math.exp(rate * t)
        total_value = futures_price * parsed.notional
        sign = 1.0 if parsed.direction == "buy" else -1.0

        return PricingResult(
            price=round(total_value * sign, 6),
            delta=round(parsed.notional * sign, 6),
            spot_ref=spot,
            pricing_model="cost-of-carry",
        )

    def _price_perpetual(self, parsed: ParsedTrade, spot: float) -> PricingResult:
        """Price a perpetual swap (price tracks spot)."""
        total_value = spot * parsed.notional
        sign = 1.0 if parsed.direction == "buy" else -1.0

        return PricingResult(
            price=round(total_value * sign, 6),
            delta=round(parsed.notional * sign, 6),
            spot_ref=spot,
            pricing_model="perpetual-mark",
        )

    def _price_swap_placeholder(
        self, parsed: ParsedTrade, spot: float
    ) -> PricingResult:
        """Placeholder pricing for swaps (full implementation in Phase 2)."""
        return PricingResult(
            price=round(spot * parsed.notional, 6),
            spot_ref=spot,
            pricing_model="swap-placeholder",
        )
