"""Jupiter Risk Engine -- main entry point.

Loads configuration, initializes the model registry, connects to NATS,
starts the risk computation loop, and serves the HTTP API.
"""

import asyncio
import logging
import signal
import sys
from contextlib import asynccontextmanager
from typing import AsyncIterator

import uvicorn

from .config import Settings
from .engine import RiskEngine
from .http_server import create_app
from .models import model_registry
from .nats_consumer import RiskNATSConsumer
from .nats_publisher import RiskNATSPublisher

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(name)s: %(message)s",
    stream=sys.stdout,
)
logger = logging.getLogger("risk_engine")


async def _run_computation_loop(
    engine: RiskEngine,
    interval_ms: int,
    shutdown_event: asyncio.Event,
) -> None:
    """Periodically compute and publish risk metrics for dirty books."""
    interval_s = interval_ms / 1000.0
    logger.info("Risk computation loop started (interval=%d ms)", interval_ms)
    while not shutdown_event.is_set():
        try:
            await engine.compute_and_publish()
        except Exception:
            logger.exception("Error in risk computation loop")
        try:
            await asyncio.wait_for(shutdown_event.wait(), timeout=interval_s)
        except asyncio.TimeoutError:
            pass  # normal: timeout means we loop again
    logger.info("Risk computation loop stopped.")


async def async_main() -> None:
    """Full async startup: NATS + computation loop + HTTP server."""
    settings = Settings()
    logger.info(
        "Starting Jupiter Risk Engine (port=%d, nats=%s, interval=%d ms)",
        settings.risk_engine_port,
        settings.nats_url,
        settings.risk_publish_interval_ms,
    )

    # ---- 1. Initialize model registry ----
    plugins_dir = settings.model_plugins_dir or ""
    model_registry.discover_and_load(plugins_dir=plugins_dir)
    models = model_registry.list_models()
    logger.info("Loaded %d pricing model(s):", len(models))
    for name in models:
        model = model_registry.get(name)
        if model is not None:
            meta = model.metadata()
            logger.info(
                "  - %s v%s (%s): %s",
                meta.name,
                meta.version,
                meta.display_name,
                meta.description,
            )

    # ---- 2. Connect to NATS ----
    publisher: RiskNATSPublisher | None = None
    consumer: RiskNATSConsumer | None = None
    engine = RiskEngine(model_registry=model_registry, publisher=None)

    try:
        import nats as _nats_mod  # noqa: F401

        # Build a temporary connection to get JetStream for the publisher
        nc = await _nats_mod.connect(settings.nats_url)
        js = nc.jetstream()
        publisher = RiskNATSPublisher(js)
        engine.publisher = publisher
        logger.info("NATS publisher ready.")

        # Consumer uses the engine callbacks
        consumer = RiskNATSConsumer(
            nats_url=settings.nats_url,
            on_position_update=engine.on_position_update,
            on_market_tick=engine.on_market_tick,
        )
        # Reuse the already-open connection instead of opening a second one
        consumer.nc = nc
        consumer.js = js
        # Subscribe to streams
        pos_sub = await js.subscribe(
            "position.>",
            cb=consumer._handle_position,
            durable="risk-engine-positions",
            stream="POSITIONS",
        )
        consumer._subscriptions.append(pos_sub)
        md_sub = await js.subscribe(
            "md.>",
            cb=consumer._handle_market_data,
            durable="risk-engine-marketdata",
            stream="MARKETDATA",
        )
        consumer._subscriptions.append(md_sub)
        logger.info("NATS consumer subscriptions active.")
    except Exception:
        logger.warning(
            "Could not connect to NATS at %s -- running in HTTP-only mode.",
            settings.nats_url,
            exc_info=True,
        )
        consumer = None
        publisher = None
        engine.publisher = None

    # ---- 3. Shutdown event ----
    shutdown_event = asyncio.Event()

    loop = asyncio.get_running_loop()
    for sig in (signal.SIGINT, signal.SIGTERM):
        loop.add_signal_handler(sig, shutdown_event.set)

    # ---- 4. Start computation loop ----
    compute_task = asyncio.create_task(
        _run_computation_loop(engine, settings.risk_publish_interval_ms, shutdown_event)
    )

    # ---- 5. Create and start HTTP server ----
    app = create_app(
        engine=engine,
        model_registry=model_registry,
        plugins_dir=plugins_dir,
    )

    config = uvicorn.Config(
        app,
        host="0.0.0.0",
        port=settings.risk_engine_port,
        log_level="info",
        loop="asyncio",
    )
    server = uvicorn.Server(config)

    # Run uvicorn; it blocks until shutdown
    server_task = asyncio.create_task(server.serve())

    # Wait for shutdown signal
    await shutdown_event.wait()
    logger.info("Shutdown signal received, cleaning up...")

    # ---- 6. Graceful shutdown ----
    server.should_exit = True
    await server_task

    compute_task.cancel()
    try:
        await compute_task
    except asyncio.CancelledError:
        pass

    if consumer is not None:
        await consumer.stop()

    logger.info("Jupiter Risk Engine stopped.")


def main() -> None:
    """Synchronous entry point that runs the async main."""
    try:
        asyncio.run(async_main())
    except KeyboardInterrupt:
        logger.info("Interrupted.")


if __name__ == "__main__":
    main()
