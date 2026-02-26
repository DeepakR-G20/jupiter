import json
import logging
from typing import Any

import anthropic

from .schema import ParsedTrade
from .prompt_templates import PRICING_PARSE_SYSTEM_PROMPT, PRICING_PARSE_TOOL_DEFINITION

logger = logging.getLogger(__name__)


class ClaudeTradeParser:
    """Parses natural language trade descriptions into structured ParsedTrade objects
    using the Anthropic Claude API with tool use for reliable JSON extraction."""

    def __init__(self, api_key: str, model: str = "claude-sonnet-4-20250514"):
        self.client = anthropic.Anthropic(api_key=api_key)
        self.model = model

    async def parse(self, user_input: str) -> ParsedTrade:
        """Parse natural language trade description into structured format (async).

        Uses Claude's tool use capability to extract structured trade parameters
        from free-form text.

        Args:
            user_input: Natural language trade description from the user.

        Returns:
            ParsedTrade with extracted fields.

        Raises:
            ValueError: If Claude cannot parse the input into a valid trade.
            anthropic.APIError: If the API call fails.
        """
        # The anthropic SDK's async client is separate; for now we delegate
        # to the sync implementation. In production, swap to AsyncAnthropic.
        return self.parse_sync(user_input)

    def parse_sync(self, user_input: str) -> ParsedTrade:
        """Synchronous version of parse.

        Args:
            user_input: Natural language trade description from the user.

        Returns:
            ParsedTrade with extracted fields.

        Raises:
            ValueError: If Claude cannot parse the input into a valid trade.
            anthropic.APIError: If the API call fails.
        """
        logger.info("Parsing trade input: %s", user_input)

        message = self.client.messages.create(
            model=self.model,
            max_tokens=1024,
            system=PRICING_PARSE_SYSTEM_PROMPT,
            tools=[PRICING_PARSE_TOOL_DEFINITION],
            tool_choice={"type": "tool", "name": "parse_trade"},
            messages=[
                {"role": "user", "content": user_input},
            ],
        )

        # Extract the tool use block from the response
        tool_input = self._extract_tool_input(message)
        logger.debug("Raw tool input from Claude: %s", tool_input)

        # Validate and construct the ParsedTrade
        parsed = ParsedTrade(**tool_input)
        logger.info("Parsed trade: %s", parsed)
        return parsed

    def _extract_tool_input(self, message: Any) -> dict:
        """Extract the tool call input dict from a Claude API response.

        Args:
            message: The Message response from the Anthropic API.

        Returns:
            Dictionary of parsed trade fields.

        Raises:
            ValueError: If no tool use block is found in the response.
        """
        for block in message.content:
            if block.type == "tool_use" and block.name == "parse_trade":
                return block.input

        raise ValueError(
            "Claude did not return a parse_trade tool call. "
            f"Response content: {message.content}"
        )

    @staticmethod
    def parse_from_json(raw_json: str) -> ParsedTrade:
        """Parse a raw JSON string into a ParsedTrade.

        Useful for testing or when the JSON has been obtained outside of Claude.

        Args:
            raw_json: JSON string matching the ParsedTrade schema.

        Returns:
            Validated ParsedTrade instance.

        Raises:
            json.JSONDecodeError: If the string is not valid JSON.
            pydantic.ValidationError: If the JSON does not match the schema.
        """
        data = json.loads(raw_json)
        return ParsedTrade(**data)
