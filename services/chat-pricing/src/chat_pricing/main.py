"""Main entry point for the Jupiter Chat Pricing service.

Loads configuration, creates the ChatPricingService, wires up the FastAPI
HTTP server, and starts uvicorn.
"""

import logging
import signal
import sys

from .config import Settings
from .parser.claude_parser import ClaudeTradeParser
from .parser.schema import ChatPricingResponse
from .pricer.pricing_bridge import PricingBridge
from .conversation.session import SessionManager

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(name)s: %(message)s",
)
logger = logging.getLogger(__name__)


class ChatPricingService:
    """Orchestrates the chat pricing workflow.

    Ties together the Claude parser, pricing bridge, and session management
    to handle end-to-end pricing requests from natural language.
    """

    def __init__(self, settings: Settings):
        self.settings = settings
        self.session_manager = SessionManager()
        self.bridge = PricingBridge()

        if settings.anthropic_api_key:
            self.parser = ClaudeTradeParser(
                api_key=settings.anthropic_api_key,
                model=settings.claude_model,
            )
        else:
            self.parser = None
            logger.warning(
                "No JUPITER_ANTHROPIC_API_KEY set. "
                "Claude parser is disabled; only JSON-based parsing available."
            )

    def handle_message(
        self,
        session_id: str,
        user_input: str,
        spot: float,
        vol: float | None = None,
        rate: float | None = None,
    ) -> ChatPricingResponse:
        """Handle a user pricing request end-to-end.

        Args:
            session_id: Unique session identifier.
            user_input: Natural language trade description.
            spot: Current spot price of the underlying.
            vol: Implied volatility override (or use default).
            rate: Risk-free rate override (or use default).

        Returns:
            ChatPricingResponse with parsed trade, pricing result, and display message.
        """
        session = self.session_manager.get_or_create(session_id)
        session.add_message("user", user_input)

        vol = vol if vol is not None else self.settings.default_vol
        rate = rate if rate is not None else self.settings.default_rate

        try:
            # Step 1: Parse the trade
            if self.parser is None:
                return ChatPricingResponse(
                    success=False,
                    display_message="Parser is not configured. Set JUPITER_ANTHROPIC_API_KEY.",
                    error_message="No API key configured",
                )

            parsed = self.parser.parse_sync(user_input)

            # Step 2: Price the trade
            result = self.bridge.price_parsed_trade(parsed, spot=spot, vol=vol, rate=rate)

            # Step 3: Format response
            display = self._format_response(parsed, result)
            session.add_message("assistant", display)

            return ChatPricingResponse(
                success=True,
                display_message=display,
                parsed_trade=parsed,
                pricing_result=result,
            )

        except Exception as e:
            logger.exception("Error processing pricing request")
            error_msg = f"Error: {e}"
            session.add_message("assistant", error_msg)
            return ChatPricingResponse(
                success=False,
                display_message=error_msg,
                error_message=str(e),
            )

    def _format_response(self, parsed, result) -> str:
        """Format a human-readable pricing response."""
        lines = []
        lines.append(f"Trade: {parsed.direction.upper()} {parsed.notional} {parsed.notional_ccy} "
                      f"{parsed.underlying} {parsed.instrument_type}")

        if parsed.instrument_type == "option":
            lines.append(f"  Type: {parsed.option_type or 'call'}")
            lines.append(f"  Strike: {parsed.strike}")

        if parsed.expiry_tenor:
            lines.append(f"  Expiry: {parsed.expiry_tenor}")
        elif parsed.expiry_date:
            lines.append(f"  Expiry: {parsed.expiry_date}")

        if parsed.exchange:
            lines.append(f"  Exchange: {parsed.exchange}")

        lines.append("")
        lines.append(f"Price: {result.price:,.6f}")
        lines.append(f"Spot Ref: {result.spot_ref}")
        lines.append(f"Model: {result.pricing_model}")

        if result.delta is not None:
            lines.append(f"Delta: {result.delta:,.6f}")
        if result.gamma is not None:
            lines.append(f"Gamma: {result.gamma:,.6f}")
        if result.vega is not None:
            lines.append(f"Vega: {result.vega:,.6f}")
        if result.theta is not None:
            lines.append(f"Theta: {result.theta:,.6f}")
        if result.rho is not None:
            lines.append(f"Rho: {result.rho:,.6f}")
        if result.implied_vol is not None:
            lines.append(f"Implied Vol: {result.implied_vol:.2%}")

        return "\n".join(lines)


def main():
    """Main entry point.

    Loads configuration, creates the ChatPricingService, wires up the FastAPI
    application, and starts uvicorn.  Handles SIGINT / SIGTERM for graceful
    shutdown.
    """
    # Deferred imports to avoid circular dependency (http_server imports
    # ChatPricingService from this module).
    import uvicorn
    from .http_server import create_app
    from .spot_lookup import SpotPriceLookup

    settings = Settings()
    logger.info("Starting Jupiter Chat Pricing Service on port %d", settings.chat_pricing_port)
    logger.info("Claude model: %s", settings.claude_model)
    logger.info("Risk Engine: %s", settings.risk_engine_addr)
    logger.info("NATS: %s", settings.nats_url)
    logger.info("Redis: %s", settings.redis_url)

    service = ChatPricingService(settings)
    spot_lookup = SpotPriceLookup(redis_url=settings.redis_url)
    app = create_app(service, settings, spot_lookup=spot_lookup)

    # Graceful-shutdown handler — uvicorn catches SIGINT/SIGTERM by default,
    # but we log explicitly so operators see clean shutdown messages.
    def _handle_shutdown(signum, frame):
        sig_name = signal.Signals(signum).name
        logger.info("Received %s — shutting down Chat Pricing Service.", sig_name)
        sys.exit(0)

    signal.signal(signal.SIGINT, _handle_shutdown)
    signal.signal(signal.SIGTERM, _handle_shutdown)

    logger.info("Chat Pricing HTTP API starting on 0.0.0.0:%d", settings.chat_pricing_port)

    uvicorn.run(
        app,
        host="0.0.0.0",
        port=settings.chat_pricing_port,
        log_level="info",
    )


if __name__ == "__main__":
    main()
