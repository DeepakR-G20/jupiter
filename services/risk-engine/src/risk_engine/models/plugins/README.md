# Risk Engine Model Plugins

Place custom pricing model files (`.py`) in this directory. They will be auto-discovered and loaded at startup.

## How to add a plugin model

1. Create a new `.py` file in this directory (e.g., `my_model.py`).
2. Import and subclass `PricingModel` from the risk engine:

```python
from risk_engine.models.base import (
    PricingModel,
    PricingInput,
    PricingOutput,
    ModelMetadata,
    ModelCapability,
)

class MyCustomModel(PricingModel):
    def metadata(self) -> ModelMetadata:
        return ModelMetadata(
            name="my_custom_model",
            version="1.0.0",
            display_name="My Custom Model",
            author="Your Name",
            description="Description of your model",
            supported_instrument_types=["european_option"],
            supported_asset_classes=["equity"],
            capabilities=[ModelCapability.PRICE, ModelCapability.GREEKS],
        )

    def price(self, input: PricingInput) -> PricingOutput:
        # Your pricing logic here
        return PricingOutput(price=0.0)
```

3. Restart the risk engine (or trigger a hot-reload). The model will be automatically discovered, instantiated, and registered.

## Notes

- Files starting with `_` are ignored.
- Each file can contain multiple `PricingModel` subclasses; all will be registered.
- Plugin models can overwrite built-in models if they use the same `name` in metadata.
