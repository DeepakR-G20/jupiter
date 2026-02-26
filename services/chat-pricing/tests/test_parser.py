"""Tests for the parser module: schema validation, prompt templates, and JSON parsing.

NOTE: These tests do NOT call the actual Claude API. They verify:
  1. ParsedTrade schema validation for various valid/invalid inputs
  2. PricingResult schema validation
  3. ChatPricingResponse schema validation
  4. The prompt templates are well-formed
  5. The ClaudeTradeParser.parse_from_json static method
"""

import json
import math

import pytest
from pydantic import ValidationError

from chat_pricing.parser.schema import ChatPricingResponse, ParsedTrade, PricingResult
from chat_pricing.parser.prompt_templates import (
    PRICING_PARSE_SYSTEM_PROMPT,
    PRICING_PARSE_TOOL_DEFINITION,
)
from chat_pricing.parser.claude_parser import ClaudeTradeParser
from chat_pricing.pricer.pricing_bridge import (
    PricingBridge,
    black_scholes,
    _tenor_to_years,
    _norm_cdf,
    _norm_pdf,
)
from chat_pricing.conversation.session import ChatSession, SessionManager
from chat_pricing.config import Settings


# ============================================================================
# ParsedTrade schema tests
# ============================================================================


class TestParsedTradeSchema:
    """Test ParsedTrade Pydantic model validation."""

    def test_minimal_valid_trade(self):
        """Minimum required fields should produce a valid ParsedTrade."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            notional=10.0,
            notional_ccy="BTC",
        )
        assert trade.underlying == "BTC"
        assert trade.instrument_type == "option"
        assert trade.notional == 10.0
        assert trade.notional_ccy == "BTC"
        assert trade.direction == "buy"  # default
        assert trade.option_type is None
        assert trade.strike is None
        assert trade.expiry_tenor is None
        assert trade.expiry_date is None
        assert trade.exchange is None

    def test_full_btc_call_option(self):
        """Full BTC call option with all fields."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="call",
            strike=68000.0,
            expiry_tenor="3M",
            notional=10.0,
            notional_ccy="BTC",
            direction="buy",
            exchange="Deribit",
        )
        assert trade.strike == 68000.0
        assert trade.option_type == "call"
        assert trade.expiry_tenor == "3M"
        assert trade.exchange == "Deribit"

    def test_eth_put_option(self):
        """ETH put option with expiry date."""
        trade = ParsedTrade(
            underlying="ETH",
            instrument_type="option",
            option_type="put",
            strike=4000.0,
            expiry_date="2025-06-01",
            notional=5.0,
            notional_ccy="ETH",
            direction="sell",
            exchange="Deribit",
        )
        assert trade.option_type == "put"
        assert trade.direction == "sell"
        assert trade.expiry_date == "2025-06-01"

    def test_es_future(self):
        """ES futures contract."""
        trade = ParsedTrade(
            underlying="ES",
            instrument_type="future",
            expiry_tenor="3M",
            notional=50.0,
            notional_ccy="contracts",
            direction="buy",
        )
        assert trade.instrument_type == "future"
        assert trade.notional_ccy == "contracts"

    def test_fx_option(self):
        """EURUSD FX option with fractional strike."""
        trade = ParsedTrade(
            underlying="EURUSD",
            instrument_type="option",
            option_type="call",
            strike=1.10,
            expiry_tenor="6M",
            notional=1000000.0,
            notional_ccy="USD",
            direction="buy",
        )
        assert trade.strike == 1.10
        assert trade.notional == 1000000.0

    def test_perpetual(self):
        """BTC perpetual swap."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="perpetual",
            notional=100.0,
            notional_ccy="BTC",
            direction="sell",
            exchange="Binance",
        )
        assert trade.instrument_type == "perpetual"

    def test_swap(self):
        """GBPUSD swap."""
        trade = ParsedTrade(
            underlying="GBPUSD",
            instrument_type="swap",
            expiry_tenor="2Y",
            notional=10000000.0,
            notional_ccy="GBP",
            direction="buy",
        )
        assert trade.instrument_type == "swap"

    def test_equity_option(self):
        """AAPL equity option with specific expiry date."""
        trade = ParsedTrade(
            underlying="AAPL",
            instrument_type="option",
            option_type="call",
            strike=200.0,
            expiry_date="2025-03-28",
            notional=500.0,
            notional_ccy="contracts",
            direction="buy",
        )
        assert trade.underlying == "AAPL"
        assert trade.strike == 200.0

    def test_missing_required_fields(self):
        """Missing required fields should raise ValidationError."""
        with pytest.raises(ValidationError):
            ParsedTrade(
                underlying="BTC",
                # missing instrument_type, notional, notional_ccy
            )

    def test_missing_underlying(self):
        """Missing underlying should raise ValidationError."""
        with pytest.raises(ValidationError):
            ParsedTrade(
                instrument_type="option",
                notional=10.0,
                notional_ccy="BTC",
            )

    def test_direction_default(self):
        """Direction should default to 'buy'."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="future",
            notional=1.0,
            notional_ccy="BTC",
        )
        assert trade.direction == "buy"

    def test_serialization_roundtrip(self):
        """ParsedTrade should survive JSON serialization roundtrip."""
        original = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="call",
            strike=68000.0,
            expiry_tenor="3M",
            notional=10.0,
            notional_ccy="BTC",
            direction="buy",
            exchange="Deribit",
        )
        json_str = original.model_dump_json()
        restored = ParsedTrade.model_validate_json(json_str)
        assert original == restored


# ============================================================================
# PricingResult schema tests
# ============================================================================


class TestPricingResultSchema:
    """Test PricingResult Pydantic model validation."""

    def test_minimal_result(self):
        """Minimum valid PricingResult."""
        result = PricingResult(price=1234.56)
        assert result.price == 1234.56
        assert result.delta is None
        assert result.pricing_model == ""

    def test_full_result(self):
        """Full PricingResult with all Greeks."""
        result = PricingResult(
            price=5000.0,
            delta=0.55,
            gamma=0.001,
            vega=150.0,
            theta=-20.0,
            rho=5.0,
            implied_vol=0.80,
            spot_ref=67000.0,
            pricing_model="black-scholes",
        )
        assert result.delta == 0.55
        assert result.implied_vol == 0.80
        assert result.pricing_model == "black-scholes"

    def test_negative_price(self):
        """Negative price is valid (e.g., selling)."""
        result = PricingResult(price=-1234.56)
        assert result.price == -1234.56


# ============================================================================
# ChatPricingResponse schema tests
# ============================================================================


class TestChatPricingResponseSchema:
    """Test ChatPricingResponse Pydantic model."""

    def test_success_response(self):
        """Successful response with parsed trade and result."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="call",
            strike=68000.0,
            expiry_tenor="3M",
            notional=10.0,
            notional_ccy="BTC",
        )
        result = PricingResult(price=50000.0, pricing_model="black-scholes")
        resp = ChatPricingResponse(
            success=True,
            display_message="Priced successfully",
            parsed_trade=trade,
            pricing_result=result,
        )
        assert resp.success is True
        assert resp.parsed_trade is not None
        assert resp.pricing_result is not None
        assert resp.error_message is None

    def test_error_response(self):
        """Error response."""
        resp = ChatPricingResponse(
            success=False,
            display_message="Something went wrong",
            error_message="API timeout",
        )
        assert resp.success is False
        assert resp.parsed_trade is None
        assert resp.error_message == "API timeout"


# ============================================================================
# Prompt template tests
# ============================================================================


class TestPromptTemplates:
    """Test that prompt templates and tool definitions are well-formed."""

    def test_system_prompt_is_non_empty(self):
        """System prompt should not be empty."""
        assert len(PRICING_PARSE_SYSTEM_PROMPT) > 100

    def test_system_prompt_contains_key_fields(self):
        """System prompt should mention all required fields."""
        for field in [
            "underlying",
            "instrument_type",
            "option_type",
            "strike",
            "expiry_tenor",
            "expiry_date",
            "notional",
            "notional_ccy",
            "direction",
            "exchange",
        ]:
            assert field in PRICING_PARSE_SYSTEM_PROMPT, f"Missing field: {field}"

    def test_system_prompt_contains_examples(self):
        """System prompt should contain multiple examples."""
        assert PRICING_PARSE_SYSTEM_PROMPT.count('"underlying"') >= 5

    def test_tool_definition_structure(self):
        """Tool definition should have the correct structure."""
        assert PRICING_PARSE_TOOL_DEFINITION["name"] == "parse_trade"
        assert "input_schema" in PRICING_PARSE_TOOL_DEFINITION
        schema = PRICING_PARSE_TOOL_DEFINITION["input_schema"]
        assert schema["type"] == "object"
        assert "properties" in schema
        assert "required" in schema

    def test_tool_definition_required_fields(self):
        """Tool definition should require the key fields."""
        required = PRICING_PARSE_TOOL_DEFINITION["input_schema"]["required"]
        for field in ["underlying", "instrument_type", "notional", "notional_ccy", "direction"]:
            assert field in required, f"Missing required field: {field}"

    def test_tool_definition_properties(self):
        """Tool definition should define all expected properties."""
        props = PRICING_PARSE_TOOL_DEFINITION["input_schema"]["properties"]
        expected_props = [
            "underlying",
            "instrument_type",
            "option_type",
            "strike",
            "expiry_tenor",
            "expiry_date",
            "notional",
            "notional_ccy",
            "direction",
            "exchange",
        ]
        for prop in expected_props:
            assert prop in props, f"Missing property: {prop}"


# ============================================================================
# ClaudeTradeParser.parse_from_json tests
# ============================================================================


class TestParseFromJson:
    """Test the static JSON parsing method (no API call needed)."""

    def test_parse_btc_call(self):
        """Parse a BTC call option from JSON."""
        raw = json.dumps({
            "underlying": "BTC",
            "instrument_type": "option",
            "option_type": "call",
            "strike": 68000,
            "expiry_tenor": "3M",
            "expiry_date": None,
            "notional": 10,
            "notional_ccy": "BTC",
            "direction": "buy",
            "exchange": None,
        })
        trade = ClaudeTradeParser.parse_from_json(raw)
        assert trade.underlying == "BTC"
        assert trade.strike == 68000.0
        assert trade.option_type == "call"

    def test_parse_eth_put(self):
        """Parse an ETH put from JSON."""
        raw = json.dumps({
            "underlying": "ETH",
            "instrument_type": "option",
            "option_type": "put",
            "strike": 4000,
            "expiry_date": "2025-06-01",
            "notional": 5,
            "notional_ccy": "ETH",
            "direction": "sell",
            "exchange": "Deribit",
        })
        trade = ClaudeTradeParser.parse_from_json(raw)
        assert trade.direction == "sell"
        assert trade.exchange == "Deribit"

    def test_parse_invalid_json(self):
        """Invalid JSON should raise an error."""
        with pytest.raises(json.JSONDecodeError):
            ClaudeTradeParser.parse_from_json("not valid json")

    def test_parse_missing_fields(self):
        """Missing required fields should raise ValidationError."""
        raw = json.dumps({"underlying": "BTC"})
        with pytest.raises(ValidationError):
            ClaudeTradeParser.parse_from_json(raw)

    def test_parse_perpetual(self):
        """Parse a perpetual swap from JSON."""
        raw = json.dumps({
            "underlying": "BTC",
            "instrument_type": "perpetual",
            "option_type": None,
            "strike": None,
            "expiry_tenor": None,
            "expiry_date": None,
            "notional": 100,
            "notional_ccy": "BTC",
            "direction": "sell",
            "exchange": "Binance",
        })
        trade = ClaudeTradeParser.parse_from_json(raw)
        assert trade.instrument_type == "perpetual"
        assert trade.direction == "sell"


# ============================================================================
# Black-Scholes and Pricing Bridge tests
# ============================================================================


class TestBlackScholes:
    """Test the local Black-Scholes implementation."""

    def test_atm_call(self):
        """ATM call should have delta near 0.5."""
        result = black_scholes(
            spot=100, strike=100, time_to_expiry=1.0, vol=0.20, rate=0.05
        )
        assert 0.5 < result["delta"] < 0.75  # slightly above 0.5 due to drift
        assert result["price"] > 0
        assert result["gamma"] > 0
        assert result["vega"] > 0

    def test_atm_put(self):
        """ATM put should have negative delta near -0.5."""
        result = black_scholes(
            spot=100, strike=100, time_to_expiry=1.0, vol=0.20, rate=0.05,
            option_type="put",
        )
        assert -0.75 < result["delta"] < -0.25
        assert result["price"] > 0

    def test_deep_itm_call(self):
        """Deep ITM call should have delta near 1.0."""
        result = black_scholes(
            spot=200, strike=100, time_to_expiry=1.0, vol=0.20, rate=0.05
        )
        assert result["delta"] > 0.95
        assert result["price"] > 95  # at least intrinsic

    def test_deep_otm_call(self):
        """Deep OTM call should have delta near 0."""
        result = black_scholes(
            spot=50, strike=100, time_to_expiry=0.25, vol=0.20, rate=0.05
        )
        assert result["delta"] < 0.01
        assert result["price"] < 1.0

    def test_put_call_parity(self):
        """Verify put-call parity: C - P = S - K*e^(-rT)."""
        S, K, T, vol, r = 100, 100, 1.0, 0.30, 0.05
        call = black_scholes(S, K, T, vol, r, "call")
        put = black_scholes(S, K, T, vol, r, "put")
        parity_lhs = call["price"] - put["price"]
        parity_rhs = S - K * math.exp(-r * T)
        assert abs(parity_lhs - parity_rhs) < 1e-8

    def test_expired_option_call_itm(self):
        """Expired ITM call should return intrinsic value."""
        result = black_scholes(
            spot=110, strike=100, time_to_expiry=0, vol=0.20, rate=0.05
        )
        assert result["price"] == 10.0
        assert result["delta"] == 1.0

    def test_expired_option_call_otm(self):
        """Expired OTM call should be worthless."""
        result = black_scholes(
            spot=90, strike=100, time_to_expiry=0, vol=0.20, rate=0.05
        )
        assert result["price"] == 0.0
        assert result["delta"] == 0.0

    def test_expired_option_put_itm(self):
        """Expired ITM put should return intrinsic value."""
        result = black_scholes(
            spot=90, strike=100, time_to_expiry=0, vol=0.20, rate=0.05,
            option_type="put",
        )
        assert result["price"] == 10.0
        assert result["delta"] == -1.0

    def test_high_vol_increases_price(self):
        """Higher vol should give a higher option price."""
        low_vol = black_scholes(100, 100, 1.0, 0.10, 0.05)
        high_vol = black_scholes(100, 100, 1.0, 0.50, 0.05)
        assert high_vol["price"] > low_vol["price"]

    def test_vega_is_positive(self):
        """Vega should always be positive for vanilla options."""
        result = black_scholes(100, 100, 1.0, 0.20, 0.05)
        assert result["vega"] > 0


class TestTenorToYears:
    """Test tenor string parsing."""

    def test_days(self):
        assert abs(_tenor_to_years("1D") - 1 / 365) < 1e-10

    def test_weeks(self):
        assert abs(_tenor_to_years("2W") - 14 / 365) < 1e-10

    def test_months(self):
        assert abs(_tenor_to_years("3M") - 0.25) < 1e-10

    def test_years(self):
        assert abs(_tenor_to_years("1Y") - 1.0) < 1e-10

    def test_half_year(self):
        assert abs(_tenor_to_years("6M") - 0.5) < 1e-10

    def test_lowercase(self):
        assert abs(_tenor_to_years("3m") - 0.25) < 1e-10

    def test_invalid_tenor(self):
        with pytest.raises(ValueError):
            _tenor_to_years("3X")

    def test_none_tenor(self):
        with pytest.raises(ValueError):
            _tenor_to_years(None)


class TestPricingBridge:
    """Test the PricingBridge with various instrument types."""

    def setup_method(self):
        self.bridge = PricingBridge()

    def test_price_btc_call(self):
        """Price a BTC call option."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="call",
            strike=68000.0,
            expiry_tenor="3M",
            notional=10.0,
            notional_ccy="BTC",
            direction="buy",
        )
        result = self.bridge.price_parsed_trade(trade, spot=67000.0, vol=0.80, rate=0.05)
        assert result.pricing_model == "black-scholes"
        assert result.price > 0  # buying a call costs money
        assert result.delta > 0  # call has positive delta
        assert result.spot_ref == 67000.0
        assert result.implied_vol == 0.80

    def test_price_btc_put_sell(self):
        """Price selling a BTC put option (should yield positive price = premium received)."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="put",
            strike=68000.0,
            expiry_tenor="3M",
            notional=10.0,
            notional_ccy="BTC",
            direction="sell",
        )
        result = self.bridge.price_parsed_trade(trade, spot=67000.0, vol=0.80, rate=0.05)
        assert result.pricing_model == "black-scholes"
        # Selling: price is negative (premium received as negative cost)
        # but from seller perspective, sign convention: sell = negative notional value
        assert result.price < 0  # seller receives premium

    def test_price_future(self):
        """Price a futures contract."""
        trade = ParsedTrade(
            underlying="ES",
            instrument_type="future",
            expiry_tenor="3M",
            notional=50.0,
            notional_ccy="contracts",
            direction="buy",
        )
        result = self.bridge.price_parsed_trade(trade, spot=5000.0, vol=0.20, rate=0.05)
        assert result.pricing_model == "cost-of-carry"
        assert result.price > 0
        assert result.delta > 0

    def test_price_perpetual(self):
        """Price a perpetual swap."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="perpetual",
            notional=100.0,
            notional_ccy="BTC",
            direction="sell",
            exchange="Binance",
        )
        result = self.bridge.price_parsed_trade(trade, spot=67000.0)
        assert result.pricing_model == "perpetual-mark"
        assert result.price < 0  # selling
        assert result.spot_ref == 67000.0

    def test_price_swap_placeholder(self):
        """Price a swap (placeholder)."""
        trade = ParsedTrade(
            underlying="GBPUSD",
            instrument_type="swap",
            expiry_tenor="2Y",
            notional=10000000.0,
            notional_ccy="GBP",
            direction="buy",
        )
        result = self.bridge.price_parsed_trade(trade, spot=1.27)
        assert result.pricing_model == "swap-placeholder"

    def test_option_without_strike_raises(self):
        """Option without strike should raise ValueError."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="call",
            expiry_tenor="3M",
            notional=10.0,
            notional_ccy="BTC",
        )
        with pytest.raises(ValueError, match="Strike is required"):
            self.bridge.price_parsed_trade(trade, spot=67000.0)

    def test_option_without_expiry_raises(self):
        """Option without expiry should raise ValueError."""
        trade = ParsedTrade(
            underlying="BTC",
            instrument_type="option",
            option_type="call",
            strike=68000.0,
            notional=10.0,
            notional_ccy="BTC",
        )
        with pytest.raises(ValueError, match="expiry_tenor or expiry_date"):
            self.bridge.price_parsed_trade(trade, spot=67000.0)


# ============================================================================
# Conversation session tests
# ============================================================================


class TestChatSession:
    """Test chat session management."""

    def test_create_session(self):
        session = ChatSession("test-1")
        assert session.session_id == "test-1"
        assert session.message_count() == 0

    def test_add_and_get_messages(self):
        session = ChatSession("test-2")
        session.add_message("user", "Price a BTC call")
        session.add_message("assistant", "Here is the price...")
        history = session.get_history()
        assert len(history) == 2
        assert history[0]["role"] == "user"
        assert history[1]["role"] == "assistant"

    def test_invalid_role(self):
        session = ChatSession("test-3")
        with pytest.raises(ValueError, match="Invalid role"):
            session.add_message("invalid", "test")

    def test_clear(self):
        session = ChatSession("test-4")
        session.add_message("user", "hello")
        session.add_message("assistant", "hi")
        assert session.message_count() == 2
        session.clear()
        assert session.message_count() == 0

    def test_max_history_trimming(self):
        session = ChatSession("test-5", max_history=5)
        for i in range(10):
            session.add_message("user", f"msg {i}")
        assert session.message_count() == 5
        # Should have messages 5-9
        history = session.get_history()
        assert history[0]["content"] == "msg 5"
        assert history[-1]["content"] == "msg 9"

    def test_get_history_for_api(self):
        session = ChatSession("test-6")
        session.add_message("system", "You are a parser")
        session.add_message("user", "Price a call")
        session.add_message("assistant", "The price is...")
        api_history = session.get_history_for_api()
        assert len(api_history) == 2
        assert all(m["role"] in ("user", "assistant") for m in api_history)


class TestSessionManager:
    """Test the session manager."""

    def test_get_or_create(self):
        mgr = SessionManager()
        s1 = mgr.get_or_create("sess-1")
        s2 = mgr.get_or_create("sess-1")
        assert s1 is s2  # same object
        assert mgr.active_session_count() == 1

    def test_get_nonexistent(self):
        mgr = SessionManager()
        assert mgr.get("nonexistent") is None

    def test_remove(self):
        mgr = SessionManager()
        mgr.get_or_create("sess-1")
        assert mgr.remove("sess-1") is True
        assert mgr.remove("sess-1") is False
        assert mgr.active_session_count() == 0

    def test_multiple_sessions(self):
        mgr = SessionManager()
        mgr.get_or_create("a")
        mgr.get_or_create("b")
        mgr.get_or_create("c")
        assert mgr.active_session_count() == 3


# ============================================================================
# Config tests
# ============================================================================


class TestConfig:
    """Test configuration defaults."""

    def test_default_settings(self):
        settings = Settings()
        assert settings.anthropic_api_key == ""
        assert settings.chat_pricing_port == 9006
        assert settings.claude_model == "claude-sonnet-4-20250514"
        assert settings.nats_url == "nats://localhost:4222"
        assert settings.risk_engine_addr == "localhost:9005"
        assert settings.default_vol == 0.80
        assert settings.default_rate == 0.05


# ============================================================================
# Norm CDF / PDF sanity checks
# ============================================================================


class TestNormFunctions:
    """Sanity checks on the normal distribution functions."""

    def test_norm_cdf_at_zero(self):
        assert abs(_norm_cdf(0.0) - 0.5) < 1e-10

    def test_norm_cdf_at_large_positive(self):
        assert abs(_norm_cdf(10.0) - 1.0) < 1e-10

    def test_norm_cdf_at_large_negative(self):
        assert abs(_norm_cdf(-10.0)) < 1e-10

    def test_norm_pdf_at_zero(self):
        expected = 1.0 / math.sqrt(2.0 * math.pi)
        assert abs(_norm_pdf(0.0) - expected) < 1e-10

    def test_norm_pdf_symmetry(self):
        assert abs(_norm_pdf(1.0) - _norm_pdf(-1.0)) < 1e-10

    def test_norm_pdf_positive(self):
        for x in [-3, -1, 0, 1, 3]:
            assert _norm_pdf(x) > 0
