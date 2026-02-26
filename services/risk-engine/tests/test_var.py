"""Tests for Value at Risk computation."""

import math
import pytest

from risk_engine.compute.var import historical_var, parametric_var


class TestHistoricalVaR:
    def test_known_data(self) -> None:
        """With known returns, VaR should match expected percentile."""
        # 100 returns: -0.99, -0.98, ..., -0.01, 0.00
        # 1st percentile = -0.99, so VaR = 0.99
        returns = [i / 100.0 for i in range(-99, 1)]
        var = historical_var(returns, confidence=0.99, horizon=1)
        assert abs(var - 0.99) < 0.02

    def test_all_positive_returns(self) -> None:
        """When all returns are positive, VaR at 99% should be 0 (no loss)."""
        returns = [0.01 * i for i in range(1, 101)]
        var = historical_var(returns, confidence=0.99, horizon=1)
        assert var == 0.0

    def test_empty_returns(self) -> None:
        """Empty returns list should return 0."""
        var = historical_var([], confidence=0.99, horizon=1)
        assert var == 0.0

    def test_horizon_scaling(self) -> None:
        """VaR should scale with sqrt(horizon)."""
        returns = [-0.05, -0.03, -0.01, 0.0, 0.01, 0.02, 0.03, 0.04, 0.05, 0.06]
        var_1d = historical_var(returns, confidence=0.95, horizon=1)
        var_10d = historical_var(returns, confidence=0.95, horizon=10)
        # VaR(10d) should be approximately sqrt(10) * VaR(1d)
        assert abs(var_10d - var_1d * math.sqrt(10)) < 1e-10

    def test_higher_confidence_higher_var(self) -> None:
        """Higher confidence should yield higher (or equal) VaR."""
        returns = [-0.05, -0.04, -0.03, -0.02, -0.01, 0.0, 0.01, 0.02, 0.03, 0.04]
        var_95 = historical_var(returns, confidence=0.95, horizon=1)
        var_99 = historical_var(returns, confidence=0.99, horizon=1)
        assert var_99 >= var_95

    def test_symmetric_returns(self) -> None:
        """Test VaR with symmetric returns distribution."""
        returns = [-0.10, -0.05, 0.0, 0.05, 0.10]
        var = historical_var(returns, confidence=0.95, horizon=1)
        assert var > 0.0


class TestParametricVaR:
    def test_basic(self) -> None:
        """Basic parametric VaR computation."""
        # Portfolio value of 1M, 20% annual vol, 99% confidence, 1 day
        var = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.20,
            confidence=0.99,
            horizon=1,
        )
        # Expected: 1M * 2.326 * (0.20/sqrt(252)) * 1 ~ 29,300
        assert 25_000 < var < 35_000

    def test_zero_vol(self) -> None:
        """Zero volatility should give zero VaR."""
        var = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.0,
            confidence=0.99,
            horizon=1,
        )
        assert var == 0.0

    def test_horizon_scaling(self) -> None:
        """VaR should scale with sqrt(horizon)."""
        var_1d = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.20,
            confidence=0.99,
            horizon=1,
        )
        var_10d = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.20,
            confidence=0.99,
            horizon=10,
        )
        ratio = var_10d / var_1d
        assert abs(ratio - math.sqrt(10)) < 1e-6

    def test_portfolio_value_scaling(self) -> None:
        """VaR should scale linearly with portfolio value."""
        var_1m = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.20,
            confidence=0.99,
            horizon=1,
        )
        var_2m = parametric_var(
            portfolio_value=2_000_000,
            volatility=0.20,
            confidence=0.99,
            horizon=1,
        )
        assert abs(var_2m - 2 * var_1m) < 1e-6

    def test_higher_confidence_higher_var(self) -> None:
        """99% VaR should be higher than 95% VaR."""
        var_95 = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.20,
            confidence=0.95,
            horizon=1,
        )
        var_99 = parametric_var(
            portfolio_value=1_000_000,
            volatility=0.20,
            confidence=0.99,
            horizon=1,
        )
        assert var_99 > var_95
