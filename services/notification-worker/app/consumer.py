from __future__ import annotations

import asyncio
import logging
from typing import Protocol

import aio_pika
import aiosmtplib
from aio_pika import ExchangeType
from aio_pika.abc import (
    AbstractChannel,
    AbstractIncomingMessage,
    AbstractQueue,
    AbstractRobustConnection,
)
from pydantic import ValidationError

from app.config import Settings
from app.schemas import TicketIssuedPayload

logger = logging.getLogger(__name__)


class PdfGeneratorProtocol(Protocol):
    def generate(self, ticket: TicketIssuedPayload) -> bytes: ...


class MailerProtocol(Protocol):
    async def send_ticket_email(self, ticket: TicketIssuedPayload, pdf_bytes: bytes) -> None: ...


class TicketIssuedHandler:
    """Handles `ticket.issued` messages with validation, retries, and manual ACK/DLQ."""

    def __init__(
        self,
        pdf_generator: PdfGeneratorProtocol,
        mailer: MailerProtocol,
        *,
        max_retries: int = 3,
        retry_delay_seconds: float = 2.0,
    ) -> None:
        self._pdf_generator = pdf_generator
        self._mailer = mailer
        self._max_retries = max(1, max_retries)
        self._retry_delay_seconds = max(0.0, retry_delay_seconds)

    async def handle(self, message: AbstractIncomingMessage) -> None:
        try:
            raw_json = message.body.decode("utf-8")
            payload = TicketIssuedPayload.model_validate_json(raw_json)
        except (UnicodeDecodeError, ValidationError) as exc:
            logger.warning(
                "Rejecting malformed ticket.issued payload to DLQ: %s",
                exc,
            )
            await message.reject(requeue=False)
            return

        try:
            pdf_bytes = await asyncio.to_thread(self._pdf_generator.generate, payload)
        except Exception:
            logger.exception(
                "PDF generation failed for ticket_id=%s; routing message to DLQ.",
                payload.ticket_id,
            )
            await message.reject(requeue=False)
            return

        for attempt in range(1, self._max_retries + 1):
            try:
                await self._mailer.send_ticket_email(payload, pdf_bytes)
                await message.ack()
                logger.info(
                    "Delivered ticket PDF email for ticket_id=%s to=%s",
                    payload.ticket_id,
                    payload.attendee_email,
                )
                return
            except (aiosmtplib.SMTPException, OSError, TimeoutError) as exc:
                logger.warning(
                    "Transient SMTP error for ticket_id=%s (attempt %d/%d): %s",
                    payload.ticket_id,
                    attempt,
                    self._max_retries,
                    exc,
                )
                if attempt < self._max_retries:
                    await asyncio.sleep(self._retry_delay_seconds * attempt)
            except Exception:
                logger.exception(
                    "Unexpected email delivery error for ticket_id=%s; routing to DLQ.",
                    payload.ticket_id,
                )
                await message.reject(requeue=False)
                return

        logger.error(
            "Exhausted %d SMTP delivery attempts for ticket_id=%s; routing to DLQ.",
            self._max_retries,
            payload.ticket_id,
        )
        await message.reject(requeue=False)


class RabbitMQConsumer:
    """Manages RabbitMQ topology (topic exchange + DLX/DLQ), prefetch, and graceful shutdown."""

    def __init__(self, settings: Settings, handler: TicketIssuedHandler) -> None:
        self._settings = settings
        self._handler = handler
        self._connection: AbstractRobustConnection | None = None
        self._channel: AbstractChannel | None = None
        self._queue: AbstractQueue | None = None
        self._consumer_tag: str | None = None

    async def start(self) -> None:
        self._connection = await aio_pika.connect_robust(self._settings.rabbitmq_url)
        self._channel = await self._connection.channel()
        await self._channel.set_qos(prefetch_count=self._settings.rabbitmq_prefetch_count)

        events_exchange = await self._channel.declare_exchange(
            self._settings.rabbitmq_exchange,
            ExchangeType.TOPIC,
            durable=True,
        )
        dlx_exchange = await self._channel.declare_exchange(
            self._settings.rabbitmq_dlx,
            ExchangeType.TOPIC,
            durable=True,
        )

        dlq = await self._channel.declare_queue(
            self._settings.rabbitmq_dlq,
            durable=True,
        )
        await dlq.bind(dlx_exchange, routing_key=self._settings.rabbitmq_routing_key)

        self._queue = await self._channel.declare_queue(
            self._settings.rabbitmq_queue,
            durable=True,
            arguments={
                "x-dead-letter-exchange": self._settings.rabbitmq_dlx,
                "x-dead-letter-routing-key": self._settings.rabbitmq_routing_key,
            },
        )
        await self._queue.bind(
            events_exchange,
            routing_key=self._settings.rabbitmq_routing_key,
        )

        self._consumer_tag = await self._queue.consume(
            self._handler.handle,
            no_ack=False,
        )
        logger.info(
            "Consuming queue=%s bound to %s/%s (DLX=%s -> DLQ=%s, prefetch=%d)",
            self._settings.rabbitmq_queue,
            self._settings.rabbitmq_exchange,
            self._settings.rabbitmq_routing_key,
            self._settings.rabbitmq_dlx,
            self._settings.rabbitmq_dlq,
            self._settings.rabbitmq_prefetch_count,
        )

    def is_healthy(self) -> bool:
        return (
            self._connection is not None
            and not self._connection.is_closed
            and self._channel is not None
            and not self._channel.is_closed
        )

    async def stop(self) -> None:
        if self._queue is not None and self._consumer_tag is not None:
            try:
                await self._queue.cancel(self._consumer_tag)
            except Exception as exc:
                logger.warning("Failed to cancel consumer tag cleanly: %s", exc)
            self._consumer_tag = None

        if self._channel is not None and not self._channel.is_closed:
            await self._channel.close()
        if self._connection is not None and not self._connection.is_closed:
            await self._connection.close()
        logger.info("RabbitMQ consumer stopped cleanly.")
