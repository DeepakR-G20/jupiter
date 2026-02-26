"""Tests for the Black-Scholes-Merton pricing model."""

import math
import pytest

from risk_engine.models.black_scholes import BlackScholesModel
from risk_engine.models.base import PricingInput, PricingOutput


@pytest.fixture
def bsm() -> BlackScholesModel:
    return BlackScholesModel()


def _make_input(
    spot: float = 100.0,
    strike: float = 100.0,
    time_to_expiry: float = 1.0,
    risk_free_rate: float = 0.05,
    dividend_yield: float = 0.0,
    volatility: float = 0.20,
    option_type: str = "call",
    notional: float = 1.0,
) -> PricingInput:
    return PricingInput(
        instrument_type="european_option",
        option_type=option_type,
        spot=spot,
        strike=strike,
        time_to_expiry=time_to_expiry,
        risk_free_rate=risk_free_rate,
        dividend_yield=dividend_yield,
        volatility=volatility,
        notional=notional,
    )


# ---- Call pricing tests ----


class TestCallPricing:
    def test_atm_call(self, bsm: BlackScholesModel) -> None:
        """ATM call should have a reasonable price."""
        inp = _make_input(spot=100, strike=100, option_type="call")
        out = bsm.price(inp)
        # ATM call with 20% vol, 1yr, 5% rate should be roughly 10.45
        assert 9.0 < out.price < 12.0

    def test_itm_call(self, bsm: BlackScholesModel) -> None:
        """ITM call should be more expensive than ATM."""
        atm = bsm.price(_make_input(spot=100, strike=100, option_type="call"))
        itm = bsm.price(_make_input(spot=110, strike=100, option_type="call"))
        assert itm.price > atm.price

    def test_otm_call(self, bsm: BlackScholesModel) -> None:
        """OTM call should be cheaper than ATM."""
        atm = bsm.price(_make_input(spot=100, strike=100, option_type="call"))
        otm = bsm.price(_make_input(spot=90, strike=100, option_type="call"))
        assert otm.price < atm.price

    def test_deep_otm_call_near_zero(self, bsm: BlackScholesModel) -> None:
        """Deep OTM call should have a very small price."""
        out = bsm.price(_make_input(spot=50, strike=200, option_type="call"))
        assert out.price < 0.01


# ---- Put pricing tests ----


class TestPutPricing:
    def test_atm_put(self, bsm: BlackScholesModel) -> None:
        """ATM put should have a reasonable price."""
        inp = _make_input(spot=100, strike=100, option_type="put")
        out = bsm.price(inp)
        assert 4.0 < out.price < 8.0

    def test_itm_put(self, bsm: BlackScholesModel) -> None:
        """ITM put (spot below strike) should be more expensive than ATM."""
        atm = bsm.price(_make_input(spot=100, strike=100, option_type="put"))
        itm = bsm.price(_make_input(spot=90, strike=100, option_type="put"))
        assert itm.price > atm.price

    def test_otm_put(self, bsm: BlackScholesModel) -> None:
        """OTM put (spot above strike) should be cheaper than ATM."""
        atm = bsm.price(_make_input(spot=100, strike=100, option_type="put"))
        otm = bsm.price(_make_input(spot=110, strike=100, option_type="put"))
        assert otm.price < atm.price


# ---- Put-call parity ----


class TestPutCallParity:
    """Test put-call parity: C - P = S*exp(-qT) - K*exp(-rT)."""

    @pytest.mark.parametrize(
        "spot,strike,vol",
        [
            (100, 100, 0.20),
            (100, 110, 0.30),
            (120, 100, 0.15),
            (80, 100, 0.40),
        ],
    )
    def test_put_call_parity(
        self, bsm: BlackScholesModel, spot: float, strike: float, vol: float
    ) -> None:
        r = 0.05
        q = 0.02
        T = 1.0

        call = bsm.price(
            _make_input(spot=spot, strike=strike, volatility=vol,
                        risk_free_rate=r, dividend_yield=q, option_type="call",
                        time_to_expiry=T)
        )
        put = bsm.price(
            _make_input(spot=spot, strike=strike, volatility=vol,
                        risk_free_rate=r, dividend_yield=q, option_type="put",
                        time_to_expiry=T)
        )

        lhs = call.price - put.price
        rhs = spot * math.exp(-q * T) - strike * math.exp(-r * T)
        assert abs(lhs - rhs) < 1e-8, (
            f"Put-call parity violated: C-P={lhs:.8f}, S*exp(-qT)-K*exp(-rT)={rhs:.8f}"
        )


# ---- Greeks sign tests ----


class TestGreeksSigns:
    def test_call_delta_positive(self, bsm: BlackScholesModel) -> None:
        """Call delta should be positive."""
        out = bsm.price(_make_input(option_type="call"))
        assert out.delta is not None
        assert out.delta > 0.0

    def test_put_delta_negative(self, bsm: BlackScholesModel) -> None:
        """Put delta should be negative."""
        out = bsm.price(_make_input(option_type="put"))
        assert out.delta is not None
        assert out.delta < 0.0

    def test_call_delta_between_0_and_1(self, bsm: BlackScholesModel) -> None:
        """Call delta should be between 0 and 1."""
        out = bsm.price(_make_input(option_type="call"))
        assert out.delta is not None
        assert 0.0 < out.delta < 1.0

    def test_put_delta_between_minus1_and_0(self, bsm: BlackScholesModel) -> None:
        """Put delta should be between -1 and 0."""
        out = bsm.price(_make_input(option_type="put"))
        assert out.delta is not None
        assert -1.0 < out.delta < 0.0

    def test_gamma_positive(self, bsm: BlackScholesModel) -> None:
        """Gamma should be positive for both calls and puts."""
        call_out = bsm.price(_make_input(option_type="call"))
        put_out = bsm.price(_make_input(option_type="put"))
        assert call_out.gamma is not None and call_out.gamma > 0.0
        assert put_out.gamma is not None and put_out.gamma > 0.0

    def test_vega_positive(self, bsm: BlackScholesModel) -> None:
        """Vega should be positive for both calls and puts."""
        call_out = bsm.price(_make_input(option_type="call"))
        put_out = bsm.price(_make_input(option_type="put"))
        assert call_out.vega is not None and call_out.vega > 0.0
        assert put_out.vega is not None and put_out.vega > 0.0

    def test_call_rho_positive(self, bsm: BlackScholesModel) -> None:
        """Call rho should be positive (call value increases with rates)."""
        out = bsm.price(_make_input(option_type="call"))
        assert out.rho is not None
        assert out.rho > 0.0

    def test_put_rho_negative(self, bsm: BlackScholesModel) -> None:
        """Put rho should be negative (put value decreases with rates)."""
        out = bsm.price(_make_input(option_type="put"))
        assert out.rho is not None
        assert out.rho < 0.0

    def test_gamma_same_for_call_and_put(self, bsm: BlackScholesModel) -> None:
        """Gamma should be the same for call and put with same params."""
        call_out = bsm.price(_make_input(option_type="call"))
        put_out = bsm.price(_make_input(option_type="put"))
        assert call_out.gamma is not None and put_out.gamma is not None
        assert abs(call_out.gamma - put_out.gamma) < 1e-10

    def test_vega_same_for_call_and_put(self, bsm: BlackScholesModel) -> None:
        """Vega should be the same for call and put with same params."""
        call_out = bsm.price(_make_input(option_type="call"))
        put_out = bsm.price(_make_input(option_type="put"))
        assert call_out.vega is not None and put_out.vega is not None
        assert abs(call_out.vega - put_out.vega) < 1e-10


# ---- Edge cases ----


class TestEdgeCases:
    def test_expired_call_itm(self, bsm: BlackScholesModel) -> None:
        """Expired ITM call should equal intrinsic value."""
        out = bsm.price(_make_input(spot=110, strike=100, time_to_expiry=0.0, option_type="call"))
        assert abs(out.price - 10.0) < 1e-10

    def test_expired_call_otm(self, bsm: BlackScholesModel) -> None:
        """Expired OTM call should be worth zero."""
        out = bsm.price(_make_input(spot=90, strike=100, time_to_expiry=0.0, option_type="call"))
        assert abs(out.price) < 1e-10

    def test_expired_put_itm(self, bsm: BlackScholesModel) -> None:
        """Expired ITM put should equal intrinsic value."""
        out = bsm.price(_make_input(spot=90, strike=100, time_to_expiry=0.0, option_type="put"))
        assert abs(out.price - 10.0) < 1e-10

    def test_expired_put_otm(self, bsm: BlackScholesModel) -> None:
        """Expired OTM put should be worth zero."""
        out = bsm.price(_make_input(spot=110, strike=100, time_to_expiry=0.0, option_type="put"))
        assert abs(out.price) < 1e-10

    def test_zero_vol_itm_call(self, bsm: BlackScholesModel) -> None:
        """Zero vol ITM call should equal discounted intrinsic value."""
        out = bsm.price(
            _make_input(spot=110, strike=100, volatility=0.0, option_type="call",
                        risk_free_rate=0.05, time_to_expiry=1.0)
        )
        # Forward = 110 * exp(0.05) ~ 115.64, intrinsic = 115.64 - 100 = 15.64
        # Discounted: 15.64 * exp(-0.05) ~ 14.88
        fwd = 110.0 * math.exp(0.05)
        expected = (fwd - 100.0) * math.exp(-0.05)
        assert abs(out.price - expected) < 1e-6

    def test_zero_vol_otm_call(self, bsm: BlackScholesModel) -> None:
        """Zero vol OTM call should be worth zero."""
        out = bsm.price(
            _make_input(spot=90, strike=100, volatility=0.0, option_type="call",
                        risk_free_rate=0.05, time_to_expiry=1.0)
        )
        # Forward = 90 * exp(0.05) ~ 94.60, still OTM
        assert abs(out.price) < 1e-10

    def test_validate_negative_spot(self, bsm: BlackScholesModel) -> None:
        """Should raise ValueError for negative spot."""
        inp = _make_input(spot=-100)
        with pytest.raises(ValueError, match="Spot must be positive"):
            bsm.validate_input(inp)

    def test_validate_negative_time(self, bsm: BlackScholesModel) -> None:
        """Should raise ValueError for negative time to expiry."""
        inp = _make_input(time_to_expiry=-1.0)
        with pytest.raises(ValueError, match="Time to expiry cannot be negative"):
            bsm.validate_input(inp)

    def test_metadata(self, bsm: BlackScholesModel) -> None:
        """Model metadata should be correct."""
        meta = bsm.metadata()
        assert meta.name == "black_scholes"
        assert meta.version == "1.0.0"
        assert "european_option" in meta.supported_instrument_types

    def test_batch_pricing(self, bsm: BlackScholesModel) -> None:
        """Batch pricing should return same results as individual pricing."""
        inputs = [
            _make_input(spot=100, strike=100, option_type="call"),
            _make_input(spot=100, strike=110, option_type="put"),
            _make_input(spot=120, strike=100, option_type="call"),
        ]
        batch_results = bsm.price_batch(inputs)
        individual_results = [bsm.price(inp) for inp in inputs]

        assert len(batch_results) == len(individual_results)
        for br, ir in zip(batch_results, individual_results):
            assert abs(br.price - ir.price) < 1e-12
