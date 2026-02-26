"""NATS JetStream publisher for computed risk metrics."""

import json
import logging
from typing import Any

from nats.js.client import JetStreamContext

logger = logging.getLogger(__name__)


class RiskNATSPublisher:
    """Publishes risk computation results to NATS JetStream.

    Publishes to subjects under the ``risk.`` namespace:
    - ``risk.greeks.{book_id}`` -- aggregated Greeks per book
    - ``risk.pnl.{book_id}``   -- P&L snapshots per book
    - ``risk.var.{book_id}``    -- VaR results per book
    """

    def __init__(self, js: JetStreamContext) -> None:
        self.js = js

    async def publish_greeks(self, book_id: str, data: dict[str, Any]) -> None:
        """Publish aggregated Greeks for a book."""
        subject = f"risk.greeks.{book_id}"
        payload = json.dumps(data).encode()
        ack = await self.js.publish(subject, payload)
        logger.debug("Published Greeks for book=%s (stream=%s, seq=%d)", book_id, ack.stream, ack.seq)

    async def publish_pnl(self, book_id: str, data: dict[str, Any]) -> None:
        """Publish P&L snapshot for a book."""
        subject = f"risk.pnl.{book_id}"
        payload = json.dumps(data).encode()
        ack = await self.js.publish(subject, payload)
        logger.debug("Published PnL for book=%s (stream=%s, seq=%d)", book_id, ack.stream, ack.seq)

    async def publish_var(self, book_id: str, data: dict[str, Any]) -> None:
        """Publish VaR result for a book."""
        subject = f"risk.var.{book_id}"
        payload = json.dumps(data).encode()
        ack = await self.js.publish(subject, payload)
        logger.debug("Published VaR for book=%s (stream=%s, seq=%d)", book_id, ack.stream, ack.seq)
