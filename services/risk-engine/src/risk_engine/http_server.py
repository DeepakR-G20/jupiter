"""FastAPI HTTP server for on-demand risk queries and pricing.

Provides REST endpoints for:
- Pricing single instruments
- Querying latest Greeks / P&L by book
- Listing and hot-reloading models
- Running stress tests
- Health checks
"""

import logging
from typing import Any

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel

logger = logging.getLogger(__name__)


# ---------------------------------------------------------------------------
# Request / Response Pydantic models
# ---------------------------------------------------------------------------


class PriceRequest(BaseModel):
    instrument_type: str = "european_option"
    option_type: str | None = "call"
    spot: float
    strike: float
    time_to_expiry: float
    risk_free_rate: float = 0.05
    dividend_yield: float = 0.0
    volatility: float
    notional: float = 1.0
    model_name: str = "black_scholes"
    extra: dict[str, Any] | None = None


class PriceResponse(BaseModel):
    price: float
    delta: float | None = None
    gamma: float | None = None
    vega: float | None = None
    theta: float | None = None
    rho: float | None = None
    implied_vol: float | None = None
    model_used: str


class StressRequest(BaseModel):
    spot_shocks: list[float] | None = None
    vol_shocks: list[float] | None = None
    model_name: str = "black_scholes"


class StressScenarioResult(BaseModel):
    shock: float
    pnl: float
    positions_priced: int


class StressResponse(BaseModel):
    spot_stress: list[StressScenarioResult] | None = None
    vol_stress: list[StressScenarioResult] | None = None
    timestamp: float


class ModelInfo(BaseModel):
    name: str
    version: str
    display_name: str
    description: str
    supported_instrument_types: list[str]
    capabilities: list[str]


class HealthResponse(BaseModel):
    status: str
    service: str
    models_loaded: int
    positions_tracked: int


# ---------------------------------------------------------------------------
# Application factory
# ---------------------------------------------------------------------------


def create_app(
    engine: Any | None = None,
    model_registry: Any | None = None,
    plugins_dir: str = "",
) -> FastAPI:
    """Create and configure the FastAPI application.

    Parameters
    ----------
    engine : RiskEngine instance (provides pricing, Greeks, P&L, stress)
    model_registry : ModelRegistry instance (for model listing / reload)
    plugins_dir : directory path for model plugins (used during hot-reload)
    """
    app = FastAPI(
        title="Jupiter Risk Engine",
        description="Real-time risk computation and pricing service",
        version="0.1.0",
    )

    # Store references on app.state so they are accessible from route handlers
    app.state.engine = engine
    app.state.registry = model_registry
    app.state.plugins_dir = plugins_dir

    # ------------------------------------------------------------------
    # Health
    # ------------------------------------------------------------------

    @app.get("/health", response_model=HealthResponse, tags=["health"])
    async def health_check() -> HealthResponse:
        models_loaded = len(app.state.registry.list_models()) if app.state.registry else 0
        positions = len(app.state.engine.positions) if app.state.engine else 0
        return HealthResponse(
            status="healthy",
            service="jupiter-risk-engine",
            models_loaded=models_loaded,
            positions_tracked=positions,
        )

    # ------------------------------------------------------------------
    # Pricing
    # ------------------------------------------------------------------

    @app.post("/api/v1/risk/price", response_model=PriceResponse, tags=["pricing"])
    async def price_instrument(req: PriceRequest) -> PriceResponse:
        """Price a single instrument using the specified model."""
        if app.state.engine is None:
            raise HTTPException(status_code=503, detail="Risk engine not initialized")

        try:
            result = app.state.engine.price_single(req.model_dump())
            return PriceResponse(**result)
        except ValueError as exc:
            raise HTTPException(status_code=400, detail=str(exc))
        except Exception as exc:
            logger.exception("Error pricing instrument")
            raise HTTPException(status_code=500, detail=str(exc))

    # ------------------------------------------------------------------
    # Greeks
    # ------------------------------------------------------------------

    @app.get("/api/v1/risk/greeks/{book_id}", tags=["risk"])
    async def get_greeks(book_id: str) -> dict[str, Any]:
        """Get the latest computed Greeks for a book."""
        if app.state.engine is None:
            raise HTTPException(status_code=503, detail="Risk engine not initialized")

        result = app.state.engine.get_latest_greeks(book_id)
        if result is None:
            raise HTTPException(status_code=404, detail=f"No Greeks data for book '{book_id}'")
        return result

    # ------------------------------------------------------------------
    # P&L
    # ------------------------------------------------------------------

    @app.get("/api/v1/risk/pnl/{book_id}", tags=["risk"])
    async def get_pnl(book_id: str) -> dict[str, Any]:
        """Get the latest computed P&L for a book."""
        if app.state.engine is None:
            raise HTTPException(status_code=503, detail="Risk engine not initialized")

        result = app.state.engine.get_latest_pnl(book_id)
        if result is None:
            raise HTTPException(status_code=404, detail=f"No PnL data for book '{book_id}'")
        return result

    # ------------------------------------------------------------------
    # Models
    # ------------------------------------------------------------------

    @app.get("/api/v1/risk/models", response_model=list[ModelInfo], tags=["models"])
    async def list_models() -> list[ModelInfo]:
        """List all available pricing models."""
        if app.state.registry is None:
            raise HTTPException(status_code=503, detail="Model registry not initialized")

        models: list[ModelInfo] = []
        for name in app.state.registry.list_models():
            model = app.state.registry.get(name)
            if model is not None:
                meta = model.metadata()
                models.append(ModelInfo(
                    name=meta.name,
                    version=meta.version,
                    display_name=meta.display_name,
                    description=meta.description,
                    supported_instrument_types=meta.supported_instrument_types,
                    capabilities=[c.value for c in meta.capabilities],
                ))
        return models

    @app.post("/api/v1/risk/models/reload", tags=["models"])
    async def reload_models() -> dict[str, Any]:
        """Hot-reload model plugins from the configured plugins directory."""
        if app.state.registry is None:
            raise HTTPException(status_code=503, detail="Model registry not initialized")

        plugins_dir = app.state.plugins_dir
        app.state.registry.reload_plugins(plugins_dir)
        loaded = app.state.registry.list_models()
        return {"status": "reloaded", "models": loaded}

    # ------------------------------------------------------------------
    # Stress test
    # ------------------------------------------------------------------

    @app.post("/api/v1/risk/stress", response_model=StressResponse, tags=["risk"])
    async def run_stress_test(req: StressRequest) -> StressResponse:
        """Run a stress test across all tracked positions."""
        if app.state.engine is None:
            raise HTTPException(status_code=503, detail="Risk engine not initialized")

        try:
            result = app.state.engine.run_stress_test(
                spot_shocks=req.spot_shocks,
                vol_shocks=req.vol_shocks,
                model_name=req.model_name,
            )
            return StressResponse(
                spot_stress=[StressScenarioResult(**s) for s in result.get("spot_stress", [])] or None,
                vol_stress=[StressScenarioResult(**s) for s in result.get("vol_stress", [])] or None,
                timestamp=result["timestamp"],
            )
        except ValueError as exc:
            raise HTTPException(status_code=400, detail=str(exc))
        except Exception as exc:
            logger.exception("Error running stress test")
            raise HTTPException(status_code=500, detail=str(exc))

    # ------------------------------------------------------------------
    # Prometheus metrics
    # ------------------------------------------------------------------

    @app.get("/metrics", tags=["monitoring"])
    async def metrics():
        from prometheus_client import generate_latest, CONTENT_TYPE_LATEST
        from starlette.responses import Response

        return Response(content=generate_latest(), media_type=CONTENT_TYPE_LATEST)

    return app
