import importlib.util
import inspect
import logging
import os
from pathlib import Path
from typing import Dict, List, Optional

from .base import PricingModel

logger = logging.getLogger(__name__)


class ModelRegistry:
    """Registry for pricing models with auto-discovery and plugin support."""

    def __init__(self) -> None:
        self._models: Dict[str, PricingModel] = {}

    def register(self, model: PricingModel) -> None:
        """Register a pricing model instance."""
        meta = model.metadata()
        key = meta.name
        if key in self._models:
            logger.warning(
                "Overwriting existing model '%s' (version %s) with version %s",
                key,
                self._models[key].metadata().version,
                meta.version,
            )
        self._models[key] = model
        logger.info(
            "Registered model: %s v%s (%s)",
            meta.name,
            meta.version,
            meta.display_name,
        )

    def get(self, name: str) -> Optional[PricingModel]:
        """Get a model by name."""
        return self._models.get(name)

    def list_models(self) -> List[str]:
        """List all registered model names."""
        return list(self._models.keys())

    def discover_and_load(self, plugins_dir: str = "") -> None:
        """Discover and load built-in models and optional plugin models."""
        self._load_builtins()
        if plugins_dir:
            self._load_plugins(plugins_dir)

    def reload_plugins(self, plugins_dir: str) -> None:
        """Hot-reload plugin models from the given directory."""
        # Remove existing plugin models (those not built-in)
        builtin_names = {"black_scholes", "sabr", "monte_carlo"}
        plugin_names = [n for n in self._models if n not in builtin_names]
        for name in plugin_names:
            del self._models[name]
            logger.info("Unloaded plugin model: %s", name)
        # Re-load plugins
        if plugins_dir:
            self._load_plugins(plugins_dir)

    def _load_builtins(self) -> None:
        """Load built-in models shipped with the risk engine."""
        from .black_scholes import BlackScholesModel
        from .monte_carlo import MonteCarloModel
        from .sabr import SABRModel

        self.register(BlackScholesModel())
        self.register(SABRModel())
        self.register(MonteCarloModel())

    def _load_plugins(self, plugins_dir: str) -> None:
        """Load plugin models from a directory of Python files."""
        plugin_path = Path(plugins_dir)
        if not plugin_path.is_dir():
            logger.warning("Plugins directory does not exist: %s", plugins_dir)
            return

        for filepath in sorted(plugin_path.glob("*.py")):
            if filepath.name.startswith("_"):
                continue
            try:
                self._load_module(filepath)
            except Exception:
                logger.exception("Failed to load plugin: %s", filepath)

    def _load_module(self, filepath: Path) -> None:
        """Load a Python file, find PricingModel subclasses, instantiate and register."""
        module_name = f"risk_engine_plugin_{filepath.stem}"
        spec = importlib.util.spec_from_file_location(module_name, filepath)
        if spec is None or spec.loader is None:
            logger.error("Cannot load module spec from: %s", filepath)
            return

        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)

        for _name, obj in inspect.getmembers(module, inspect.isclass):
            if (
                issubclass(obj, PricingModel)
                and obj is not PricingModel
                and not inspect.isabstract(obj)
            ):
                instance = obj()
                self.register(instance)
                logger.info(
                    "Loaded plugin model '%s' from %s",
                    instance.metadata().name,
                    filepath,
                )


# Global singleton registry
model_registry = ModelRegistry()
