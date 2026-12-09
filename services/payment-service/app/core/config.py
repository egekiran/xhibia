from __future__ import annotations

from functools import lru_cache
from urllib.parse import quote_plus

from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_file=".env",
        env_file_encoding="utf-8",
        extra="ignore",
    )

    app_name: str = "xhibia-payment"
    app_env: str = "production"
    app_debug: bool = False
    log_level: str = "INFO"

    http_host: str = "0.0.0.0"
    http_port: int = 8004
    grpc_enabled: bool = True
    grpc_host: str = "0.0.0.0"
    grpc_port: int = 50051

    db_host: str = "postgres"
    db_port: int = 5432
    db_database: str = "xhibia_payment"
    db_username: str = "xhibia"
    db_password: str = ""
    database_url_override: str | None = Field(default=None, validation_alias="DATABASE_URL")

    jwt_issuer: str = "xhibia-auth"
    auth_service_public_key_url: str = "http://auth-service:8001/api/v1/auth/public-key"
    jwt_public_key: str | None = None
    jwt_public_key_cache_ttl: int = 3600
    jwt_public_key_http_timeout: float = 5.0

    @property
    def database_url(self) -> str:
        if self.database_url_override:
            return self.database_url_override
        user = quote_plus(self.db_username)
        password = quote_plus(self.db_password)
        return (
            f"postgresql+asyncpg://{user}:{password}"
            f"@{self.db_host}:{self.db_port}/{self.db_database}"
        )


@lru_cache(maxsize=1)
def get_settings() -> Settings:
    return Settings()
