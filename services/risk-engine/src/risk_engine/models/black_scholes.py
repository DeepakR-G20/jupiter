"""Complete Black-Scholes-Merton pricing model for European vanilla options."""

import math
from typing import List

from .base import (
    ModelCapability,
    ModelMetadata,
    PricingInput,
    PricingModel,
    PricingOutput,
)

# Cumulative standard normal distribution
_norm_cdf = math.erfc


def norm_cdf(x: float) -> float:
    """Standard normal cumulative distribution function."""
    return 0.5 * math.erfc(-x / math.sqrt(2.0))


def norm_pdf(x: float) -> float:
    """Standard normal probability density function."""
    return math.exp(-0.5 * x * x) / math.sqrt(2.0 * math.pi)


class BlackScholesModel(PricingModel):
    """Black-Scholes-Merton model for European vanilla options.

    Supports calls and puts with full Greeks computation.
    Uses the math module for single-instrument pricing efficiency.
    """

    def metadata(self) -> ModelMetadata:
        return ModelMetadata(
            name="black_scholes",
            version="1.0.0",
            display_name="Black-Scholes-Merton",
            author="Jupiter Quant Team",
            description=(
                "Standard BSM model for European vanilla options with full "
                "Greeks (delta, gamma, vega, theta, rho)."
            ),
            supported_instrument_types=["european_option"],
            supported_asset_classes=["equity", "fx", "commodity"],
            capabilities=[
                ModelCapability.PRICE,
                ModelCapability.GREEKS,
                ModelCapability.IMPLIED_VOL,
            ],
        )

    def price(self, input: PricingInput) -> PricingOutput:
        self.validate_input(input)

        S = input.spot
        K = input.strike
        T = input.time_to_expiry
        r = input.risk_free_rate
        q = input.dividend_yield
        sigma = input.volatility
        is_call = (input.option_type or "call").lower() == "call"

        # Edge case: expired option
        if T <= 0.0:
            intrinsic = max(S - K, 0.0) if is_call else max(K - S, 0.0)
            delta = 1.0 if (is_call and S > K) else (-1.0 if (not is_call and S < K) else 0.0)
            return PricingOutput(
                price=intrinsic,
                delta=delta,
                gamma=0.0,
                vega=0.0,
                theta=0.0,
                rho=0.0,
            )

        # Edge case: zero volatility
        if sigma <= 1e-12:
            df = math.exp(-r * T)
            fwd = S * math.exp((r - q) * T)
            if is_call:
                intrinsic = max(fwd - K, 0.0) * df
                delta = math.exp(-q * T) if fwd > K else 0.0
            else:
                intrinsic = max(K - fwd, 0.0) * df
                delta = -math.exp(-q * T) if fwd < K else 0.0
            return PricingOutput(
                price=intrinsic,
                delta=delta,
                gamma=0.0,
                vega=0.0,
                theta=0.0,
                rho=0.0,
            )

        sqrt_T = math.sqrt(T)
        d1 = (math.log(S / K) + (r - q + 0.5 * sigma * sigma) * T) / (
            sigma * sqrt_T
        )
        d2 = d1 - sigma * sqrt_T

        exp_qT = math.exp(-q * T)
        exp_rT = math.exp(-r * T)

        Nd1 = norm_cdf(d1)
        Nd2 = norm_cdf(d2)
        nd1 = norm_pdf(d1)

        if is_call:
            price = S * exp_qT * Nd1 - K * exp_rT * Nd2
            delta = exp_qT * Nd1
            rho = K * T * exp_rT * Nd2 / 100.0
            theta = (
                -(S * nd1 * sigma * exp_qT) / (2.0 * sqrt_T)
                - r * K * exp_rT * Nd2
                + q * S * exp_qT * Nd1
            ) / 365.0
        else:
            Nmd1 = norm_cdf(-d1)
            Nmd2 = norm_cdf(-d2)
            price = K * exp_rT * Nmd2 - S * exp_qT * Nmd1
            delta = -exp_qT * Nmd1
            rho = -K * T * exp_rT * Nmd2 / 100.0
            theta = (
                -(S * nd1 * sigma * exp_qT) / (2.0 * sqrt_T)
                + r * K * exp_rT * Nmd2
                - q * S * exp_qT * Nmd1
            ) / 365.0

        gamma = (nd1 * exp_qT) / (S * sigma * sqrt_T)
        vega = S * exp_qT * nd1 * sqrt_T / 100.0

        return PricingOutput(
            price=price,
            delta=delta,
            gamma=gamma,
            vega=vega,
            theta=theta,
            rho=rho,
        )
