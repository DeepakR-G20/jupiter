"""Value at Risk (VaR) computation."""

import math
from typing import List, Optional

import numpy as np


def historical_var(
    returns: List[float],
    confidence: float = 0.99,
    horizon: int = 1,
) -> float:
    """Compute historical Value at Risk.

    Parameters
    ----------
    returns : list of historical return observations (e.g. daily log returns)
    confidence : confidence level (e.g. 0.99 for 99% VaR)
    horizon : holding period in days (VaR is scaled by sqrt(horizon))

    Returns
    -------
    VaR as a positive number representing the loss at the given confidence level.
    """
    if not returns:
        return 0.0

    arr = np.array(returns)
    # VaR is the negative of the quantile at (1 - confidence)
    quantile = float(np.percentile(arr, (1.0 - confidence) * 100.0))
    var = -quantile * math.sqrt(horizon)
    return max(var, 0.0)


def parametric_var(
    portfolio_value: float,
    volatility: float,
    confidence: float = 0.99,
    horizon: int = 1,
) -> float:
    """Compute parametric (variance-covariance) Value at Risk.

    Assumes normally distributed returns.

    Parameters
    ----------
    portfolio_value : total portfolio value
    volatility : portfolio return volatility (annualized)
    confidence : confidence level (e.g. 0.99 for 99% VaR)
    horizon : holding period in days

    Returns
    -------
    VaR as a positive number representing the loss at the given confidence level.
    """
    from scipy.stats import norm

    z_score = norm.ppf(confidence)
    daily_vol = volatility / math.sqrt(252.0)
    var = portfolio_value * z_score * daily_vol * math.sqrt(horizon)
    return max(var, 0.0)
