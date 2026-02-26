from abc import ABC, abstractmethod
from dataclasses import dataclass, field
from typing import Dict, Any, Optional, List
from enum import Enum


class ModelCapability(Enum):
    PRICE = "price"
    GREEKS = "greeks"
    IMPLIED_VOL = "implied_vol"
    MONTE_CARLO = "monte_carlo"


@dataclass(frozen=True)
class ModelMetadata:
    name: str
    version: str
    display_name: str
    author: str
    description: str
    supported_instrument_types: List[str]
    supported_asset_classes: List[str]
    capabilities: List[ModelCapability]


@dataclass
class PricingInput:
    instrument_type: str
    option_type: Optional[str]
    spot: float
    strike: float
    time_to_expiry: float  # in years
    risk_free_rate: float
    dividend_yield: float
    volatility: float
    notional: float
    extra: Dict[str, Any] = field(default_factory=dict)


@dataclass
class PricingOutput:
    price: float
    delta: Optional[float] = None
    gamma: Optional[float] = None
    vega: Optional[float] = None
    theta: Optional[float] = None
    rho: Optional[float] = None
    implied_vol: Optional[float] = None
    extra: Dict[str, Any] = field(default_factory=dict)


class PricingModel(ABC):
    @abstractmethod
    def metadata(self) -> ModelMetadata: ...

    @abstractmethod
    def price(self, input: PricingInput) -> PricingOutput: ...

    def price_batch(self, inputs: List[PricingInput]) -> List[PricingOutput]:
        return [self.price(inp) for inp in inputs]

    def validate_input(self, input: PricingInput) -> None:
        if input.spot <= 0:
            raise ValueError(f"Spot must be positive, got {input.spot}")
        if input.time_to_expiry < 0:
            raise ValueError(f"Time to expiry cannot be negative")
