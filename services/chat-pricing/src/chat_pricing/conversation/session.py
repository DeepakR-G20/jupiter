"""Chat session management for pricing conversations.

Maintains conversation history per user session so that follow-up messages
can reference prior context (e.g., "same trade but with a 70k strike").
"""

import logging
import time
from dataclasses import dataclass, field
from typing import Any, Optional

logger = logging.getLogger(__name__)


@dataclass
class ChatMessage:
    """A single message in a chat session."""

    role: str          # "user", "assistant", or "system"
    content: str
    timestamp: float = field(default_factory=time.time)


class ChatSession:
    """Manages conversation history for a user's pricing chat session.

    Each session tracks the full message history so that Claude can use
    prior context to resolve ambiguous follow-up requests.

    Attributes:
        session_id: Unique identifier for this session.
        history: Ordered list of ChatMessage objects.
        created_at: Timestamp when the session was created.
        max_history: Maximum number of messages to retain (to bound token usage).
    """

    def __init__(self, session_id: str, max_history: int = 50):
        self.session_id = session_id
        self.history: list[ChatMessage] = []
        self.created_at: float = time.time()
        self.max_history = max_history

        # Conversational context for follow-up references
        self.last_parsed_trade: Optional[Any] = None  # ParsedTrade or ParsedStrategyTrade
        self.last_pricing_result: Optional[Any] = None  # PricingResult dict or StrategyPricingResult dict

    def add_message(self, role: str, content: str) -> ChatMessage:
        """Add a message to the conversation history.

        Args:
            role: One of "user", "assistant", or "system".
            content: The message text.

        Returns:
            The created ChatMessage.
        """
        if role not in ("user", "assistant", "system"):
            raise ValueError(f"Invalid role: {role}. Must be user, assistant, or system.")

        msg = ChatMessage(role=role, content=content)
        self.history.append(msg)

        # Trim history if it exceeds the maximum
        if len(self.history) > self.max_history:
            trimmed = len(self.history) - self.max_history
            self.history = self.history[trimmed:]
            logger.debug(
                "Session %s: trimmed %d old messages", self.session_id, trimmed
            )

        return msg

    def get_history(self) -> list[dict]:
        """Return the conversation history as a list of dicts.

        Each dict has 'role' and 'content' keys, suitable for passing
        directly to the Anthropic messages API.

        Returns:
            List of message dicts.
        """
        return [{"role": m.role, "content": m.content} for m in self.history]

    def get_history_for_api(self) -> list[dict]:
        """Return history filtered for the Anthropic API (user/assistant only).

        System messages are excluded since they go in the system parameter.

        Returns:
            List of message dicts with role in {user, assistant}.
        """
        return [
            {"role": m.role, "content": m.content}
            for m in self.history
            if m.role in ("user", "assistant")
        ]

    def clear(self) -> None:
        """Clear all conversation history and context for this session."""
        self.history.clear()
        self.last_parsed_trade = None
        self.last_pricing_result = None
        logger.info("Session %s: history and context cleared", self.session_id)

    def message_count(self) -> int:
        """Return the number of messages in the session."""
        return len(self.history)

    # ------------------------------------------------------------------
    # Conversational context helpers
    # ------------------------------------------------------------------

    def set_last_parsed_trade(self, parsed_trade: Any) -> None:
        """Store the most recently parsed trade (single-leg or strategy).

        Args:
            parsed_trade: A ParsedTrade or ParsedStrategyTrade instance.
        """
        self.last_parsed_trade = parsed_trade
        logger.debug(
            "Session %s: stored last_parsed_trade=%s",
            self.session_id,
            type(parsed_trade).__name__,
        )

    def set_last_pricing_result(self, pricing_result: Any) -> None:
        """Store the most recent pricing result.

        Args:
            pricing_result: A PricingResult, StrategyPricingResult, or
                dict representation of either.
        """
        self.last_pricing_result = pricing_result
        logger.debug(
            "Session %s: stored last_pricing_result=%s",
            self.session_id,
            type(pricing_result).__name__,
        )

    def build_context_prompt(self) -> str:
        """Build a context string from the session's last trade and result.

        This string is intended to be appended to the system prompt when
        passing follow-up messages to Claude, so that the model can
        resolve references like "same trade", "change the strike",
        "make it a 6M expiry", etc.

        Returns:
            A multi-line context string.  Returns an empty string if
            no prior trade context exists.
        """
        parts: list[str] = []

        if self.last_parsed_trade is not None:
            trade = self.last_parsed_trade
            # Support both Pydantic models (with .model_dump) and plain dicts
            if hasattr(trade, "model_dump"):
                trade_dict = trade.model_dump()
            elif isinstance(trade, dict):
                trade_dict = trade
            else:
                trade_dict = {"repr": repr(trade)}

            parts.append("PRIOR TRADE CONTEXT (the user's most recent trade):")
            for key, value in trade_dict.items():
                if value is not None:
                    parts.append(f"  {key}: {value}")

        if self.last_pricing_result is not None:
            result = self.last_pricing_result
            if hasattr(result, "model_dump"):
                result_dict = result.model_dump()
            elif hasattr(result, "to_dict"):
                result_dict = result.to_dict()
            elif isinstance(result, dict):
                result_dict = result
            else:
                result_dict = {"repr": repr(result)}

            parts.append("")
            parts.append("PRIOR PRICING RESULT:")
            # Only include key summary fields, not the full payoff data
            summary_keys = [
                "price", "delta", "gamma", "vega", "theta", "rho",
                "implied_vol", "spot_ref", "pricing_model",
                "strategy_name", "total_price", "total_delta",
                "total_gamma", "total_vega", "total_theta",
                "max_profit", "max_loss", "breakeven_points",
            ]
            for key in summary_keys:
                if key in result_dict and result_dict[key] is not None:
                    parts.append(f"  {key}: {result_dict[key]}")

        if not parts:
            return ""

        header = (
            "\n\n--- CONVERSATION CONTEXT ---\n"
            "The user may reference the prior trade below. "
            "If the user says 'same trade', 'change the strike', "
            "'make it 6M', or similar follow-up phrasing, use the "
            "prior trade as the base and apply the requested modifications.\n"
        )
        return header + "\n".join(parts) + "\n--- END CONTEXT ---\n"

    def has_context(self) -> bool:
        """Return True if this session has prior trade context."""
        return self.last_parsed_trade is not None

    def clear_context(self) -> None:
        """Clear only the trade context, preserving message history."""
        self.last_parsed_trade = None
        self.last_pricing_result = None
        logger.debug("Session %s: trade context cleared", self.session_id)

    def __repr__(self) -> str:
        return (
            f"ChatSession(id={self.session_id!r}, "
            f"messages={len(self.history)}, "
            f"has_context={self.has_context()}, "
            f"created_at={self.created_at})"
        )


class SessionManager:
    """Manages multiple chat sessions, keyed by session ID.

    In Phase 1 this is an in-memory store. Later phases will persist
    sessions to a database or cache.
    """

    def __init__(self, max_history_per_session: int = 50):
        self._sessions: dict[str, ChatSession] = {}
        self._max_history = max_history_per_session

    def get_or_create(self, session_id: str) -> ChatSession:
        """Retrieve an existing session or create a new one.

        Args:
            session_id: Unique session identifier.

        Returns:
            The ChatSession for the given ID.
        """
        if session_id not in self._sessions:
            self._sessions[session_id] = ChatSession(
                session_id=session_id,
                max_history=self._max_history,
            )
            logger.info("Created new chat session: %s", session_id)
        return self._sessions[session_id]

    def get(self, session_id: str) -> Optional[ChatSession]:
        """Retrieve a session by ID, or None if it does not exist."""
        return self._sessions.get(session_id)

    def remove(self, session_id: str) -> bool:
        """Remove a session. Returns True if it existed."""
        if session_id in self._sessions:
            del self._sessions[session_id]
            logger.info("Removed chat session: %s", session_id)
            return True
        return False

    def active_session_count(self) -> int:
        """Return the number of active sessions."""
        return len(self._sessions)
