"""FastAPI HTTP server for the Jupiter Chat Pricing service.

Exposes REST endpoints so the Gateway (and other services) can send
natural-language pricing requests and receive structured responses.

Endpoints:
    POST /api/v1/chat/price           — Parse user input and price the trade.
    POST /api/v1/chat/parse           — Parse user input only (no pricing).
    GET  /api/v1/chat/sessions/{id}   — Retrieve conversation history for a session.
    GET  /health                      — Health check.
"""

import logging
import uuid

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel

from .config import Settings
from .main import ChatPricingService
from .spot_lookup import SpotPriceLookup

logger = logging.getLogger(__name__)


# ---------------------------------------------------------------------------
# Request / Response models
# ---------------------------------------------------------------------------


class ChatRequest(BaseModel):
    """Incoming pricing request from the Gateway."""

    user_input: str
    session_id: str = ""
    spot: float | None = None   # Optional override; fetched from market data if absent
    vol: float | None = None    # Implied vol override
    rate: float | None = None   # Risk-free rate override


class ParseRequest(BaseModel):
    """Request body for the parse-only endpoint."""

    user_input: str


class ChatResponse(BaseModel):
    """Response returned to the Gateway after pricing."""

    success: bool
    display_message: str
    parsed_trade: dict | None = None
    pricing_result: dict | None = None
    error_message: str | None = None


class ParseResponse(BaseModel):
    """Response returned by the parse-only endpoint."""

    success: bool
    parsed_trade: dict | None = None
    error_message: str | None = None


class SessionHistoryResponse(BaseModel):
    """Response containing a session's conversation history."""

    session_id: str
    messages: list[dict]
    message_count: int


class HealthResponse(BaseModel):
    """Health-check response."""

    status: str
    service: str
    version: str


# ---------------------------------------------------------------------------
# Application factory
# ---------------------------------------------------------------------------


def create_app(
    service: ChatPricingService,
    settings: Settings,
    spot_lookup: SpotPriceLookup | None = None,
) -> FastAPI:
    """Create and configure the FastAPI application.

    Args:
        service: The initialised ChatPricingService instance.
        settings: Service configuration.
        spot_lookup: Optional SpotPriceLookup instance.  If ``None``, one is
            created using the Redis URL from *settings*.

    Returns:
        A fully-configured FastAPI application.
    """
    app = FastAPI(
        title="Jupiter Chat Pricing",
        description="Natural-language trade parsing and pricing API",
        version="0.1.0",
    )

    if spot_lookup is None:
        spot_lookup = SpotPriceLookup(redis_url=settings.redis_url)

    # Store references on the app state so they survive across requests.
    app.state.service = service
    app.state.settings = settings
    app.state.spot_lookup = spot_lookup

    # ------------------------------------------------------------------
    # POST /api/v1/chat/price — Parse + Price
    # ------------------------------------------------------------------

    @app.post("/api/v1/chat/price", response_model=ChatResponse)
    async def price_trade(request: ChatRequest) -> ChatResponse:
        """Parse the user's natural-language input and price the resulting trade.

        If ``spot`` is not provided in the request, the service will attempt to
        look it up via Redis or hardcoded defaults based on the underlying
        extracted during parsing.
        """
        svc: ChatPricingService = app.state.service
        lookup: SpotPriceLookup = app.state.spot_lookup

        session_id = request.session_id or str(uuid.uuid4())

        # If spot is provided directly, use it.  Otherwise we need to parse
        # first to discover the underlying, then look up the spot.
        if request.spot is not None:
            result = svc.handle_message(
                session_id=session_id,
                user_input=request.user_input,
                spot=request.spot,
                vol=request.vol,
                rate=request.rate,
            )
        else:
            # Two-phase: parse first to get underlying, look up spot, then price.
            # We parse, look up spot, then call handle_message (which will
            # re-parse internally — acceptable overhead for Phase 3 simplicity).
            try:
                if svc.parser is None:
                    return ChatResponse(
                        success=False,
                        display_message="Parser is not configured. Set JUPITER_ANTHROPIC_API_KEY.",
                        error_message="No API key configured",
                    )

                parsed = svc.parser.parse_sync(request.user_input)
                spot = await lookup.get_spot(parsed.underlying)

                if spot is None:
                    return ChatResponse(
                        success=False,
                        display_message=(
                            f"Could not determine spot price for {parsed.underlying}. "
                            "Please provide a spot price in the request."
                        ),
                        parsed_trade=parsed.model_dump(),
                        error_message=f"No spot price for {parsed.underlying}",
                    )
            except Exception as exc:
                logger.exception("Error during parse/spot-lookup phase")
                return ChatResponse(
                    success=False,
                    display_message=f"Error parsing input: {exc}",
                    error_message=str(exc),
                )

            result = svc.handle_message(
                session_id=session_id,
                user_input=request.user_input,
                spot=spot,
                vol=request.vol,
                rate=request.rate,
            )

        return ChatResponse(
            success=result.success,
            display_message=result.display_message,
            parsed_trade=result.parsed_trade.model_dump() if result.parsed_trade else None,
            pricing_result=result.pricing_result.model_dump() if result.pricing_result else None,
            error_message=result.error_message,
        )

    # ------------------------------------------------------------------
    # POST /api/v1/chat/parse — Parse only (no pricing)
    # ------------------------------------------------------------------

    @app.post("/api/v1/chat/parse", response_model=ParseResponse)
    async def parse_trade(request: ParseRequest) -> ParseResponse:
        """Parse the user's natural-language input into a structured trade.

        This endpoint does **not** perform pricing — useful for validation
        or when the caller wants to inspect the parsed trade before pricing.
        """
        svc: ChatPricingService = app.state.service

        if svc.parser is None:
            return ParseResponse(
                success=False,
                error_message="Parser is not configured. Set JUPITER_ANTHROPIC_API_KEY.",
            )

        try:
            parsed = svc.parser.parse_sync(request.user_input)
            return ParseResponse(
                success=True,
                parsed_trade=parsed.model_dump(),
            )
        except Exception as exc:
            logger.exception("Error parsing trade input")
            return ParseResponse(
                success=False,
                error_message=str(exc),
            )

    # ------------------------------------------------------------------
    # GET /api/v1/chat/sessions/{session_id} — Session history
    # ------------------------------------------------------------------

    @app.get(
        "/api/v1/chat/sessions/{session_id}",
        response_model=SessionHistoryResponse,
    )
    async def get_session_history(session_id: str) -> SessionHistoryResponse:
        """Retrieve the conversation history for *session_id*.

        Returns 404 if the session does not exist.
        """
        svc: ChatPricingService = app.state.service
        session = svc.session_manager.get(session_id)

        if session is None:
            raise HTTPException(status_code=404, detail=f"Session '{session_id}' not found")

        return SessionHistoryResponse(
            session_id=session_id,
            messages=session.get_history(),
            message_count=session.message_count(),
        )

    # ------------------------------------------------------------------
    # GET /health — Health check
    # ------------------------------------------------------------------

    @app.get("/health", response_model=HealthResponse)
    async def health_check() -> HealthResponse:
        """Simple liveness probe."""
        return HealthResponse(
            status="ok",
            service="jupiter-chat-pricing",
            version="0.1.0",
        )

    # ------------------------------------------------------------------
    # Prometheus metrics
    # ------------------------------------------------------------------

    @app.get("/metrics", tags=["monitoring"])
    async def metrics():
        from prometheus_client import generate_latest, CONTENT_TYPE_LATEST
        from starlette.responses import Response

        return Response(content=generate_latest(), media_type=CONTENT_TYPE_LATEST)

    return app
