from dataclasses import dataclass, field
from typing import Dict, Any, Optional


@dataclass
class Position:
    """Represents a trading position in the portfolio."""

    position_id: str
    instrument_id: str
    instrument_type: str  # e.g. "european_option", "future", "spot"
    asset_class: str  # e.g. "equity", "fx", "commodity"
    option_type: Optional[str] = None  # "call" or "put" for options
    quantity: float = 0.0
    notional: float = 0.0
    entry_price: float = 0.0
    strike: Optional[float] = None
    expiry_years: Optional[float] = None  # time to expiry in years
    book: str = "default"
    extra: Dict[str, Any] = field(default_factory=dict)
