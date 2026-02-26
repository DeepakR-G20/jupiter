"""Monte Carlo simulation pricing model for European vanilla options."""

import logging
from typing import List, Optional

import numpy as np

from .base import (
    ModelCapability,
    ModelMetadata,
    PricingInput,
    PricingModel,
    PricingOutput,
)

logger = logging.getLogger(__name__)

_DEFAULT_NUM_PATHS = 100_000


class MonteCarloModel(PricingModel):
    """Monte Carlo simulation model for European vanilla options.

    Simulates Geometric Brownian Motion (GBM) terminal prices and computes
    option prices as the discounted average payoff.  Greeks are computed via
    finite-difference (bump-and-reprice).

    Configurable via ``input.extra``:
        - num_paths (int): number of simulation paths (default 100 000).
        - seed (int | None): random seed for reproducibility (default None).
    """

    # ------------------------------------------------------------------
    # Metadata
    # ------------------------------------------------------------------

    def metadata(self) -> ModelMetadata:
        return ModelMetadata(
            name="monte_carlo",
            version="1.0.0",
            display_name="Monte Carlo Simulation",
            author="Jupiter Quant Team",
            description=(
                "Monte Carlo GBM simulation for European vanilla options. "
                "Computes price via discounted average payoff and Greeks via "
                "finite-difference bump-and-reprice."
            ),
            supported_instrument_types=["european_option"],
            supported_asset_classes=["equity", "fx", "commodity"],
            capabilities=[
                ModelCapability.PRICE,
                ModelCapability.GREEKS,
                ModelCapability.MONTE_CARLO,
            ],
        )

    # ------------------------------------------------------------------
    # Core pricing
    # ------------------------------------------------------------------

    def price(self, input: PricingInput) -> PricingOutput:
        self.validate_input(input)

        num_paths = int(input.extra.get("num_paths", _DEFAULT_NUM_PATHS))
        seed: Optional[int] = input.extra.get("seed", None)

        is_call = (input.option_type or "call").lower() == "call"

        # --- Edge case: expired option ---
        if input.time_to_expiry <= 0.0:
            intrinsic = (
                max(input.spot - input.strike, 0.0)
                if is_call
                else max(input.strike - input.spot, 0.0)
            )
            return PricingOutput(
                price=intrinsic,
                delta=1.0 if (is_call and input.spot > input.strike)
                else (-1.0 if (not is_call and input.spot < input.strike) else 0.0),
                gamma=0.0,
                vega=0.0,
                theta=0.0,
                rho=0.0,
                extra={"std_error": 0.0, "num_paths": num_paths},
            )

        # --- Base price and standard error ---
        price, std_error = self._simulate_price(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )

        # --- Greeks via finite difference (bump-and-reprice) ---
        delta, gamma = self._compute_delta_gamma(input, is_call, num_paths, seed)
        vega = self._compute_vega(input, is_call, num_paths, seed)
        theta = self._compute_theta(input, is_call, num_paths, seed)
        rho = self._compute_rho(input, is_call, num_paths, seed)

        return PricingOutput(
            price=price,
            delta=delta,
            gamma=gamma,
            vega=vega,
            theta=theta,
            rho=rho,
            extra={"std_error": std_error, "num_paths": num_paths},
        )

    # ------------------------------------------------------------------
    # Batch pricing (vectorised outer loop)
    # ------------------------------------------------------------------

    def price_batch(self, inputs: List[PricingInput]) -> List[PricingOutput]:
        """Price a batch of inputs.

        Each input is priced independently, but the method is overridden so
        that future enhancements (e.g. GPU batching, shared random draws) have
        a clear entry point.  The current implementation delegates to
        :meth:`price` for correctness while keeping the interface explicit.
        """
        return [self.price(inp) for inp in inputs]

    # ------------------------------------------------------------------
    # Internal simulation helpers
    # ------------------------------------------------------------------

    @staticmethod
    def _simulate_terminal_prices(
        spot: float,
        time_to_expiry: float,
        risk_free_rate: float,
        dividend_yield: float,
        volatility: float,
        num_paths: int,
        seed: Optional[int],
    ) -> np.ndarray:
        """Simulate GBM terminal spot prices.

        S(T) = S(0) * exp((r - q - 0.5*sigma^2)*T + sigma*sqrt(T)*Z)
        where Z ~ N(0, 1).
        """
        rng = np.random.default_rng(seed)
        z = rng.standard_normal(num_paths)

        drift = (risk_free_rate - dividend_yield - 0.5 * volatility * volatility) * time_to_expiry
        diffusion = volatility * np.sqrt(time_to_expiry) * z

        return spot * np.exp(drift + diffusion)

    @classmethod
    def _simulate_price(
        cls,
        spot: float,
        strike: float,
        time_to_expiry: float,
        risk_free_rate: float,
        dividend_yield: float,
        volatility: float,
        is_call: bool,
        num_paths: int,
        seed: Optional[int],
    ) -> tuple:
        """Return (discounted_mean_payoff, standard_error)."""
        terminal = cls._simulate_terminal_prices(
            spot=spot,
            time_to_expiry=time_to_expiry,
            risk_free_rate=risk_free_rate,
            dividend_yield=dividend_yield,
            volatility=volatility,
            num_paths=num_paths,
            seed=seed,
        )

        if is_call:
            payoffs = np.maximum(terminal - strike, 0.0)
        else:
            payoffs = np.maximum(strike - terminal, 0.0)

        discount = np.exp(-risk_free_rate * time_to_expiry)
        discounted_payoffs = discount * payoffs

        price = float(np.mean(discounted_payoffs))
        std_error = float(np.std(discounted_payoffs, ddof=1) / np.sqrt(num_paths))

        return price, std_error

    # ------------------------------------------------------------------
    # Finite-difference Greeks
    # ------------------------------------------------------------------

    def _reprice(
        self,
        spot: float,
        strike: float,
        time_to_expiry: float,
        risk_free_rate: float,
        dividend_yield: float,
        volatility: float,
        is_call: bool,
        num_paths: int,
        seed: Optional[int],
    ) -> float:
        """Helper returning only the price (no standard error)."""
        price, _ = self._simulate_price(
            spot=spot,
            strike=strike,
            time_to_expiry=time_to_expiry,
            risk_free_rate=risk_free_rate,
            dividend_yield=dividend_yield,
            volatility=volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )
        return price

    def _compute_delta_gamma(
        self,
        input: PricingInput,
        is_call: bool,
        num_paths: int,
        seed: Optional[int],
    ) -> tuple:
        """Delta and gamma via central finite difference on spot (1% bump)."""
        bump = input.spot * 0.01  # 1% of spot

        common = dict(
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )

        price_up = self._reprice(spot=input.spot + bump, **common)
        price_down = self._reprice(spot=input.spot - bump, **common)
        price_mid = self._reprice(spot=input.spot, **common)

        delta = (price_up - price_down) / (2.0 * bump)
        gamma = (price_up - 2.0 * price_mid + price_down) / (bump * bump)

        return delta, gamma

    def _compute_vega(
        self,
        input: PricingInput,
        is_call: bool,
        num_paths: int,
        seed: Optional[int],
    ) -> float:
        """Vega via forward finite difference on volatility (1% absolute bump)."""
        bump = 0.01  # 1 vol point

        base = self._reprice(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )
        bumped = self._reprice(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility + bump,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )

        # Vega per 1% move in vol (consistent with BSM convention: /100)
        return (bumped - base) / bump / 100.0

    def _compute_theta(
        self,
        input: PricingInput,
        is_call: bool,
        num_paths: int,
        seed: Optional[int],
    ) -> float:
        """Theta via forward finite difference: decrease time by 1/365."""
        dt = 1.0 / 365.0
        new_time = input.time_to_expiry - dt
        if new_time <= 0.0:
            # At expiry -- theta is the loss of all time value
            base = self._reprice(
                spot=input.spot,
                strike=input.strike,
                time_to_expiry=input.time_to_expiry,
                risk_free_rate=input.risk_free_rate,
                dividend_yield=input.dividend_yield,
                volatility=input.volatility,
                is_call=is_call,
                num_paths=num_paths,
                seed=seed,
            )
            intrinsic = (
                max(input.spot - input.strike, 0.0)
                if is_call
                else max(input.strike - input.spot, 0.0)
            )
            return (intrinsic - base) / dt / 365.0

        base = self._reprice(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )
        bumped = self._reprice(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=new_time,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )

        # Theta per calendar day (divide total change by 365 to match BSM convention)
        return (bumped - base) / 365.0

    def _compute_rho(
        self,
        input: PricingInput,
        is_call: bool,
        num_paths: int,
        seed: Optional[int],
    ) -> float:
        """Rho via forward finite difference on risk-free rate (1bp bump)."""
        bump = 0.0001  # 1 basis point

        base = self._reprice(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )
        bumped = self._reprice(
            spot=input.spot,
            strike=input.strike,
            time_to_expiry=input.time_to_expiry,
            risk_free_rate=input.risk_free_rate + bump,
            dividend_yield=input.dividend_yield,
            volatility=input.volatility,
            is_call=is_call,
            num_paths=num_paths,
            seed=seed,
        )

        # Rho per 1% move in rate (consistent with BSM: /100)
        return (bumped - base) / bump / 100.0
