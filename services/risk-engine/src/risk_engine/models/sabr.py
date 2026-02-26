"""SABR stochastic volatility model (Hagan et al. 2002 approximation).

Computes an implied volatility from SABR parameters, then delegates to
Black-Scholes-Merton for pricing and Greeks.
"""

import math
from typing import List

from .base import (
    ModelCapability,
    ModelMetadata,
    PricingInput,
    PricingModel,
    PricingOutput,
)
from .black_scholes import BlackScholesModel, norm_cdf, norm_pdf


class SABRModel(PricingModel):
    """SABR model using Hagan et al. implied vol approximation.

    SABR parameters are passed via ``input.extra``:
        - alpha: initial volatility level (required)
        - beta: CEV exponent, 0 <= beta <= 1 (default 1.0)
        - rho: correlation between spot and vol Brownian motions (default 0.0)
        - nu: vol-of-vol (default 0.0, reduces to local vol when 0)
    """

    def __init__(self) -> None:
        self._bsm = BlackScholesModel()

    def metadata(self) -> ModelMetadata:
        return ModelMetadata(
            name="sabr",
            version="1.0.0",
            display_name="SABR (Hagan et al.)",
            author="Jupiter Quant Team",
            description=(
                "SABR stochastic volatility model. Computes implied vol via "
                "Hagan's approximation then prices with BSM."
            ),
            supported_instrument_types=["european_option"],
            supported_asset_classes=["equity", "fx", "commodity"],
            capabilities=[
                ModelCapability.PRICE,
                ModelCapability.GREEKS,
                ModelCapability.IMPLIED_VOL,
            ],
        )

    @staticmethod
    def sabr_implied_vol(
        F: float,
        K: float,
        T: float,
        alpha: float,
        beta: float,
        rho: float,
        nu: float,
    ) -> float:
        """Compute SABR implied Black volatility using Hagan et al. formula.

        Parameters
        ----------
        F : forward price
        K : strike
        T : time to expiry in years
        alpha : SABR alpha (initial vol)
        beta : SABR beta (CEV exponent)
        rho : SABR rho (spot-vol correlation)
        nu : SABR nu (vol-of-vol)

        Returns
        -------
        Implied Black volatility.
        """
        if T <= 0.0:
            return alpha

        # ATM case (F == K or very close)
        eps = 1e-12

        if abs(F - K) < eps * F:
            # ATM approximation
            FK_mid = F
            FK_beta = FK_mid ** (1.0 - beta)
            vol = alpha / FK_beta
            term1 = ((1.0 - beta) ** 2 / 24.0) * (alpha ** 2) / (FK_mid ** (2.0 - 2.0 * beta))
            term2 = 0.25 * rho * beta * nu * alpha / FK_beta
            term3 = (2.0 - 3.0 * rho ** 2) * nu ** 2 / 24.0
            vol *= 1.0 + (term1 + term2 + term3) * T
            return vol

        # General case (F != K)
        logFK = math.log(F / K)
        FK_mid = math.sqrt(F * K)
        one_minus_beta = 1.0 - beta
        FK_beta = FK_mid ** one_minus_beta

        # z and x(z) computation
        z = (nu / alpha) * FK_beta * logFK
        # Handle small nu
        if abs(nu) < eps:
            x_z = 1.0
        else:
            sqrt_term = math.sqrt(1.0 - 2.0 * rho * z + z * z)
            x_z_denom = math.log((sqrt_term + z - rho) / (1.0 - rho))
            if abs(x_z_denom) < eps:
                x_z = 1.0
            else:
                x_z = z / x_z_denom

        # Numerator
        numer = alpha
        # Denominator factors
        FK_pow = FK_mid ** one_minus_beta
        denom1 = FK_pow * (
            1.0
            + (one_minus_beta ** 2 / 24.0) * logFK ** 2
            + (one_minus_beta ** 4 / 1920.0) * logFK ** 4
        )

        # Correction factor
        corr1 = (one_minus_beta ** 2 / 24.0) * alpha ** 2 / (FK_mid ** (2.0 * one_minus_beta))
        corr2 = 0.25 * rho * beta * nu * alpha / FK_beta
        corr3 = (2.0 - 3.0 * rho ** 2) * nu ** 2 / 24.0
        correction = 1.0 + (corr1 + corr2 + corr3) * T

        vol = (numer / denom1) * x_z * correction
        return max(vol, 1e-10)

    def price(self, input: PricingInput) -> PricingOutput:
        self.validate_input(input)

        # Extract SABR parameters from extra
        alpha = input.extra.get("alpha", input.volatility)
        beta = input.extra.get("beta", 1.0)
        rho = input.extra.get("rho", 0.0)
        nu = input.extra.get("nu", 0.0)

        S = input.spot
        K = input.strike
        T = input.time_to_expiry
        r = input.risk_free_rate
        q = input.dividend_yield

        # Forward price
        F = S * math.exp((r - q) * T) if T > 0 else S

        # Compute SABR implied vol
        sabr_vol = self.sabr_implied_vol(F, K, T, alpha, beta, rho, nu)

        # Create a BSM input with the SABR implied vol
        bsm_input = PricingInput(
            instrument_type=input.instrument_type,
            option_type=input.option_type,
            spot=S,
            strike=K,
            time_to_expiry=T,
            risk_free_rate=r,
            dividend_yield=q,
            volatility=sabr_vol,
            notional=input.notional,
            extra=input.extra,
        )

        result = self._bsm.price(bsm_input)
        result.implied_vol = sabr_vol
        return result
