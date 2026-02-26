from pydantic_settings import BaseSettings


class Settings(BaseSettings):
    nats_url: str = "nats://localhost:4222"
    risk_engine_port: int = 9005
    model_plugins_dir: str = ""
    redis_url: str = "redis://localhost:6379"
    database_url: str = "postgres://jupiter:jupiter_dev@localhost:5432/jupiter"
    risk_publish_interval_ms: int = 1000  # throttle risk metric publishing
    var_interval_seconds: int = 300  # 5 minutes

    class Config:
        env_prefix = "JUPITER_"
