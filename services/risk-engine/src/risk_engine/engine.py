"""Core real-time risk computation engine.

Maintains in-memory state of positions and market data, computes risk
metrics (Greeks, P&L, VaR), and publishes results via NATS.
"""

import logging
import time
from dataclasses import asdict
from typing import Any

from .compute.greeks import PortfolioGreeks, aggregate_greeks
from .compute.pnl import PnLResult, portfolio_pnl, total_pnl
from .compute.stress import StressResult, spot_stress, vol_stress
from .compute.var import historical_var, parametric_var
from .domain.market_data import MarketData, MarketDataStore
from .domain.position import Position
from .models.base import PricingInput, PricingOutput
from .models.registry import ModelRegistry
from .nats_publisher import RiskNATSPublisher

logger = logging.getLogger(__name__)


class RiskEngine:
    """Maintains in-memory state of positions and market data, computes risk metrics.

    The engine is fed position updates and market data ticks (typically from
    NATS), tracks which books are "dirty" (need recomputation), and on each
    computation cycle prices all dirty books and publishes results.

    Parameters
    ----------
    model_registry : ModelRegistry with loaded pricing models
    publisher : optional RiskNATSPublisher for broadcasting results
    """

    def __init__(
        self,
        model_registry: ModelRegistry,
        publisher: RiskNATSPublisher | None = None,
    ) -> None:
        self.positions: dict[str, Position] = {}  # keyed by "{book_id}:{instrument_id}"
        self.market_data: MarketDataStore = MarketDataStore()
        self.publisher = publisher
        self.registry = model_registry
        self._dirty_books: set[str] = set()  # books that need recomputation

        # Cached latest results for REST API queries
        self._latest_greeks: dict[str, dict[str, Any]] = {}  # book_id -> greeks dict
        self._latest_pnl: dict[str, dict[str, Any]] = {}  # book_id -> pnl dict
        self._latest_var: dict[str, dict[str, Any]] = {}  # book_id -> var dict

    # ------------------------------------------------------------------
    # Event handlers (called by NATS consumer)
    # ------------------------------------------------------------------

    async def on_position_update(self, data: dict[str, Any]) -> None:
        """Called when a position update arrives from NATS.

        Expected fields in *data*:
            position_id, instrument_id, instrument_type, asset_class,
            book_id (or book), quantity, notional, entry_price,
            option_type (optional), strike (optional), expiry_years (optional),
            extra (optional)
        """
        book_id = data.get("book_id") or data.get("book", "default")
        instrument_id = data.get("instrument_id", "")
        key = f"{book_id}:{instrument_id}"

        position = Position(
            position_id=data.get("position_id", key),
            instrument_id=instrument_id,
            instrument_type=data.get("instrument_type", "european_option"),
            asset_class=data.get("asset_class", "equity"),
            option_type=data.get("option_type"),
            quantity=float(data.get("quantity", 0)),
            notional=float(data.get("notional", 0)),
            entry_price=float(data.get("entry_price", 0)),
            strike=float(data["strike"]) if data.get("strike") is not None else None,
            expiry_years=float(data["expiry_years"]) if data.get("expiry_years") is not None else None,
            book=book_id,
            extra=data.get("extra", {}),
        )

        self.positions[key] = position
        self._dirty_books.add(book_id)
        logger.debug("Position updated: %s (book=%s)", key, book_id)

    async def on_market_tick(self, data: dict[str, Any]) -> None:
        """Called when a market data tick arrives.

        Expected fields in *data*:
            symbol (or instrument_id), spot, volatility (optional),
            risk_free_rate (optional), dividend_yield (optional),
            bid (optional), ask (optional), historical_returns (optional)
        """
        symbol = data.get("symbol") or data.get("instrument_id", "")
        md = MarketData(
            instrument_id=symbol,
            spot=float(data.get("spot", 0)),
            risk_free_rate=float(data.get("risk_free_rate", 0.05)),
            dividend_yield=float(data.get("dividend_yield", 0.0)),
            volatility=float(data.get("volatility", 0.20)),
            bid=float(data["bid"]) if data.get("bid") is not None else None,
            ask=float(data["ask"]) if data.get("ask") is not None else None,
            historical_returns=data.get("historical_returns"),
        )
        self.market_data.set(md)

        # Market data affects all positions referencing this symbol
        for key in self.positions:
            pos = self.positions[key]
            if pos.instrument_id == symbol:
                book_id = key.split(":")[0]
                self._dirty_books.add(book_id)

        logger.debug("Market data updated: %s (spot=%.4f)", symbol, md.spot)

    # ------------------------------------------------------------------
    # Periodic computation loop
    # ------------------------------------------------------------------

    async def compute_and_publish(self) -> None:
        """Compute risk for all dirty books and publish metrics."""
        dirty = self._dirty_books.copy()
        self._dirty_books.clear()

        if not dirty:
            return

        logger.info("Computing risk for %d dirty book(s): %s", len(dirty), dirty)
        t0 = time.monotonic()

        for book_id in dirty:
            # Collect positions belonging to this book
            book_positions = [
                pos for key, pos in self.positions.items()
                if key.startswith(f"{book_id}:")
            ]

            if not book_positions:
                continue

            # ---- Greeks ----
            greeks_result = self._compute_greeks(book_id, book_positions)
            if greeks_result:
                self._latest_greeks[book_id] = greeks_result
                if self.publisher:
                    await self.publisher.publish_greeks(book_id, greeks_result)

            # ---- P&L ----
            pnl_result = self._compute_pnl(book_id, book_positions)
            if pnl_result:
                self._latest_pnl[book_id] = pnl_result
                if self.publisher:
                    await self.publisher.publish_pnl(book_id, pnl_result)

        elapsed_ms = (time.monotonic() - t0) * 1000
        logger.info("Risk computation complete for %d book(s) in %.1f ms", len(dirty), elapsed_ms)

    # ------------------------------------------------------------------
    # Internal compute helpers
    # ------------------------------------------------------------------

    def _compute_greeks(self, book_id: str, positions: list[Position]) -> dict[str, Any] | None:
        """Compute aggregated Greeks for a book using the model registry."""
        try:
            greeks_by_book = aggregate_greeks(
                positions=positions,
                market_data=self.market_data,
                registry=self.registry,
                model_name="black_scholes",
            )
            pg = greeks_by_book.get(book_id)
            if pg is None:
                return None
            return {
                "book_id": book_id,
                "delta": pg.delta,
                "gamma": pg.gamma,
                "vega": pg.vega,
                "theta": pg.theta,
                "rho": pg.rho,
                "timestamp": time.time(),
            }
        except Exception:
            logger.exception("Error computing Greeks for book %s", book_id)
            return None

    def _compute_pnl(self, book_id: str, positions: list[Position]) -> dict[str, Any] | None:
        """Compute P&L for a book."""
        try:
            pnl_results = portfolio_pnl(
                positions=positions,
                market_data=self.market_data,
            )
            total = total_pnl(pnl_results)
            position_details = [
                {
                    "position_id": r.position_id,
                    "unrealized_pnl": r.unrealized_pnl,
                    "quantity": r.quantity,
                    "entry_price": r.entry_price,
                    "current_price": r.current_price,
                }
                for r in pnl_results.values()
            ]
            return {
                "book_id": book_id,
                "total_pnl": total,
                "positions": position_details,
                "timestamp": time.time(),
            }
        except Exception:
            logger.exception("Error computing PnL for book %s", book_id)
            return None

    # ------------------------------------------------------------------
    # On-demand pricing (for REST API / chat)
    # ------------------------------------------------------------------

    def price_single(self, params: dict[str, Any]) -> dict[str, Any]:
        """Price a single instrument on demand.

        Parameters
        ----------
        params : dict with keys matching PricingInput fields plus ``model_name``

        Returns
        -------
        dict with price and Greeks
        """
        model_name = params.get("model_name", "black_scholes")
        model = self.registry.get(model_name)
        if model is None:
            raise ValueError(f"Model '{model_name}' not found in registry")

        pricing_input = PricingInput(
            instrument_type=params.get("instrument_type", "european_option"),
            option_type=params.get("option_type", "call"),
            spot=float(params["spot"]),
            strike=float(params["strike"]),
            time_to_expiry=float(params["time_to_expiry"]),
            risk_free_rate=float(params.get("risk_free_rate", 0.05)),
            dividend_yield=float(params.get("dividend_yield", 0.0)),
            volatility=float(params["volatility"]),
            notional=float(params.get("notional", 1.0)),
            extra=params.get("extra", {}),
        )

        model.validate_input(pricing_input)
        output: PricingOutput = model.price(pricing_input)

        return {
            "price": output.price,
            "delta": output.delta,
            "gamma": output.gamma,
            "vega": output.vega,
            "theta": output.theta,
            "rho": output.rho,
            "implied_vol": output.implied_vol,
            "model_used": model_name,
        }

    def run_stress_test(
        self,
        spot_shocks: list[float] | None = None,
        vol_shocks: list[float] | None = None,
        model_name: str = "black_scholes",
    ) -> dict[str, Any]:
        """Run stress tests across all positions.

        Returns a dict with ``spot_stress`` and/or ``vol_stress`` results.
        """
        all_positions = list(self.positions.values())
        result: dict[str, Any] = {"timestamp": time.time()}

        if spot_shocks:
            spot_results = spot_stress(
                positions=all_positions,
                market_data=self.market_data,
                spot_shocks=spot_shocks,
                registry=self.registry,
                model_name=model_name,
            )
            result["spot_stress"] = [
                {"shock": sr.shock, "pnl": sr.pnl, "positions_priced": sr.positions_priced}
                for sr in spot_results
            ]

        if vol_shocks:
            vol_results = vol_stress(
                positions=all_positions,
                market_data=self.market_data,
                vol_shocks=vol_shocks,
                registry=self.registry,
                model_name=model_name,
            )
            result["vol_stress"] = [
                {"shock": sr.shock, "pnl": sr.pnl, "positions_priced": sr.positions_priced}
                for sr in vol_results
            ]

        return result

    # ------------------------------------------------------------------
    # Accessors for cached results (used by HTTP API)
    # ------------------------------------------------------------------

    def get_latest_greeks(self, book_id: str) -> dict[str, Any] | None:
        """Return the most recently computed Greeks for a book."""
        return self._latest_greeks.get(book_id)

    def get_latest_pnl(self, book_id: str) -> dict[str, Any] | None:
        """Return the most recently computed P&L for a book."""
        return self._latest_pnl.get(book_id)

    def get_latest_var(self, book_id: str) -> dict[str, Any] | None:
        """Return the most recently computed VaR for a book."""
        return self._latest_var.get(book_id)
