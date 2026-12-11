from __future__ import annotations

from functools import lru_cache
from urllib.parse import quote

from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_file=".env",
        env_file_encoding="utf-8",
        extra="ignore",
    )

    app_env: str = "production"
    log_level: str = "INFO"
    health_host: str = "0.0.0.0"
    health_port: int = 8005

    rabbitmq_host: str = "rabbitmq"
    rabbitmq_port: int = 5672
    rabbitmq_user: str = "xhibia"
    rabbitmq_password: str = ""
    rabbitmq_vhost: str = "/"
    rabbitmq_exchange: str = "xhibia.events"
    rabbitmq_dlx: str = "xhibia.dlx"
    rabbitmq_queue: str = "notification.ticket_issued"
    rabbitmq_dlq: str = "notification.ticket_issued.dlq"
    rabbitmq_routing_key: str = "ticket.issued"
    rabbitmq_exhibitor_queue: str = "notification.exhibitor_provisioned"
    rabbitmq_exhibitor_dlq: str = "notification.exhibitor_provisioned.dlq"
    rabbitmq_exhibitor_routing_key: str = "exhibitor.account_provisioned"
    rabbitmq_ticket_cancelled_queue: str = "notification.ticket_cancelled"
    rabbitmq_ticket_cancelled_dlq: str = "notification.ticket_cancelled.dlq"
    rabbitmq_ticket_cancelled_routing_key: str = "ticket.cancelled"
    rabbitmq_waitlist_queue: str = "notification.waitlist_spot_available"
    rabbitmq_waitlist_dlq: str = "notification.waitlist_spot_available.dlq"
    rabbitmq_waitlist_routing_key: str = "waitlist.spot_available"
    rabbitmq_prefetch_count: int = 10
    rabbitmq_max_delivery_retries: int = 3
    rabbitmq_retry_delay_seconds: float = 2.0

    smtp_host: str = "mailpit"
    smtp_port: int = 1025
    smtp_username: str = ""
    smtp_password: str = ""
    smtp_use_tls: bool = False
    smtp_start_tls: bool = False
    smtp_timeout_seconds: float = 10.0
    smtp_from_email: str = "tickets@xhibia.local"
    smtp_from_name: str = "Xhibia Tickets"

    @property
    def rabbitmq_url(self) -> str:
        user = quote(self.rabbitmq_user, safe="")
        password = quote(self.rabbitmq_password, safe="")
        vhost = quote(self.rabbitmq_vhost.lstrip("/"), safe="")
        return f"amqp://{user}:{password}@{self.rabbitmq_host}:{self.rabbitmq_port}/{vhost}"


@lru_cache(maxsize=1)
def get_settings() -> Settings:
    return Settings()
