"""NATS JetStream consumer for position updates and market data ticks."""

import json
import logging
from typing import Any, Awaitable, Callable

import nats
from nats.aio.client import Client as NATSClient
from nats.js.client import JetStreamContext

logger = logging.getLogger(__name__)

OnPositionUpdate = Callable[[dict[str, Any]], Awaitable[None]]
OnMarketTick = Callable[[dict[str, Any]], Awaitable[None]]


class RiskNATSConsumer:
    """Subscribes to NATS JetStream streams for position and market data events.

    Parameters
    ----------
    nats_url : NATS server URL (e.g. ``nats://localhost:4222``)
    on_position_update : async callback invoked with decoded position data
    on_market_tick : async callback invoked with decoded market data tick
    """

    def __init__(
        self,
        nats_url: str,
        on_position_update: OnPositionUpdate,
        on_market_tick: OnMarketTick,
    ) -> None:
        self.nats_url = nats_url
        self.on_position_update = on_position_update
        self.on_market_tick = on_market_tick
        self.nc: NATSClient | None = None
        self.js: JetStreamContext | None = None
        self._subscriptions: list[Any] = []

    async def start(self) -> None:
        """Connect to NATS and subscribe to position and market data streams."""
        logger.info("Connecting to NATS at %s ...", self.nats_url)
        self.nc = await nats.connect(self.nats_url)
        self.js = self.nc.jetstream()
        logger.info("Connected to NATS, subscribing to JetStream subjects...")

        # Subscribe to position updates (trades booked)
        pos_sub = await self.js.subscribe(
            "position.>",
            cb=self._handle_position,
            durable="risk-engine-positions",
            stream="POSITIONS",
        )
        self._subscriptions.append(pos_sub)
        logger.info("Subscribed to position.> (stream=POSITIONS, durable=risk-engine-positions)")

        # Subscribe to market data ticks
        md_sub = await self.js.subscribe(
            "md.>",
            cb=self._handle_market_data,
            durable="risk-engine-marketdata",
            stream="MARKETDATA",
        )
        self._subscriptions.append(md_sub)
        logger.info("Subscribed to md.> (stream=MARKETDATA, durable=risk-engine-marketdata)")

    async def _handle_position(self, msg: Any) -> None:
        """Process a position update message."""
        try:
            await msg.ack()
            data: dict[str, Any] = json.loads(msg.data)
            logger.debug("Position update received: %s", data.get("instrument_id", "unknown"))
            await self.on_position_update(data)
        except Exception:
            logger.exception("Error handling position message on subject %s", msg.subject)

    async def _handle_market_data(self, msg: Any) -> None:
        """Process a market data tick message."""
        try:
            await msg.ack()
            data: dict[str, Any] = json.loads(msg.data)
            logger.debug("Market data tick received: %s", data.get("symbol", "unknown"))
            await self.on_market_tick(data)
        except Exception:
            logger.exception("Error handling market data message on subject %s", msg.subject)

    async def stop(self) -> None:
        """Unsubscribe and drain the NATS connection."""
        for sub in self._subscriptions:
            try:
                await sub.unsubscribe()
            except Exception:
                logger.warning("Error unsubscribing from %s", sub, exc_info=True)
        self._subscriptions.clear()

        if self.nc and self.nc.is_connected:
            logger.info("Draining NATS connection...")
            await self.nc.drain()
            logger.info("NATS connection drained.")
        self.nc = None
        self.js = None
