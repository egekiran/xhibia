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
from app.schemas import (
    ExhibitorProvisionedPayload,
    TicketCancelledPayload,
    TicketIssuedPayload,
    WaitlistSpotAvailablePayload,
)

logger = logging.getLogger(__name__)


class PdfGeneratorProtocol(Protocol):
    def generate(self, ticket: TicketIssuedPayload) -> bytes: ...


class MailerProtocol(Protocol):
    async def send_ticket_email(self, ticket: TicketIssuedPayload, pdf_bytes: bytes) -> None: ...


class ExhibitorMailerProtocol(Protocol):
    async def send_exhibitor_onboarding_email(
        self, payload: ExhibitorProvisionedPayload
    ) -> None: ...


class TicketCancelledMailerProtocol(Protocol):
    async def send_ticket_cancelled_email(
        self, payload: TicketCancelledPayload
    ) -> None: ...


class WaitlistMailerProtocol(Protocol):
    async def send_waitlist_spot_available_email(
        self, payload: WaitlistSpotAvailablePayload
    ) -> None: ...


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


class ExhibitorProvisionedHandler:
    """Handles `exhibitor.account_provisioned` messages with retries and manual ACK/DLQ."""

    def __init__(
        self,
        mailer: ExhibitorMailerProtocol,
        *,
        max_retries: int = 3,
        retry_delay_seconds: float = 2.0,
    ) -> None:
        self._mailer = mailer
        self._max_retries = max(1, max_retries)
        self._retry_delay_seconds = max(0.0, retry_delay_seconds)

    async def handle(self, message: AbstractIncomingMessage) -> None:
        try:
            raw_json = message.body.decode("utf-8")
            payload = ExhibitorProvisionedPayload.model_validate_json(raw_json)
        except (UnicodeDecodeError, ValidationError) as exc:
            logger.warning(
                "Rejecting malformed exhibitor.account_provisioned payload to DLQ: %s",
                exc,
            )
            await message.reject(requeue=False)
            return

        for attempt in range(1, self._max_retries + 1):
            try:
                await self._mailer.send_exhibitor_onboarding_email(payload)
                await message.ack()
                logger.info(
                    "Delivered Exhibition Portal onboarding email for company=%s to=%s",
                    payload.company_name,
                    payload.email,
                )
                return
            except (aiosmtplib.SMTPException, OSError, TimeoutError) as exc:
                logger.warning(
                    "Transient SMTP error for exhibitor onboarding to=%s (attempt %d/%d): %s",
                    payload.email,
                    attempt,
                    self._max_retries,
                    exc,
                )
                if attempt < self._max_retries:
                    await asyncio.sleep(self._retry_delay_seconds * attempt)
            except Exception:
                logger.exception(
                    "Unexpected onboarding email error for to=%s; routing to DLQ.",
                    payload.email,
                )
                await message.reject(requeue=False)
                return

        logger.error(
            "Exhausted %d SMTP delivery attempts for exhibitor onboarding to=%s; routing to DLQ.",
            self._max_retries,
            payload.email,
        )
        await message.reject(requeue=False)


class TicketCancelledHandler:
    """Handles `ticket.cancelled` messages with retries and manual ACK/DLQ."""

    def __init__(
        self,
        mailer: TicketCancelledMailerProtocol,
        *,
        max_retries: int = 3,
        retry_delay_seconds: float = 2.0,
    ) -> None:
        self._mailer = mailer
        self._max_retries = max(1, max_retries)
        self._retry_delay_seconds = max(0.0, retry_delay_seconds)

    async def handle(self, message: AbstractIncomingMessage) -> None:
        try:
            raw_json = message.body.decode("utf-8")
            payload = TicketCancelledPayload.model_validate_json(raw_json)
        except (UnicodeDecodeError, ValidationError) as exc:
            logger.warning(
                "Rejecting malformed ticket.cancelled payload to DLQ: %s",
                exc,
            )
            await message.reject(requeue=False)
            return

        for attempt in range(1, self._max_retries + 1):
            try:
                await self._mailer.send_ticket_cancelled_email(payload)
                await message.ack()
                logger.info(
                    "Delivered cancellation/refund email for ticket_id=%s to=%s",
                    payload.ticket_id,
                    payload.attendee_email,
                )
                return
            except (aiosmtplib.SMTPException, OSError, TimeoutError) as exc:
                logger.warning(
                    "Transient SMTP error for ticket.cancelled ticket_id=%s (attempt %d/%d): %s",
                    payload.ticket_id,
                    attempt,
                    self._max_retries,
                    exc,
                )
                if attempt < self._max_retries:
                    await asyncio.sleep(self._retry_delay_seconds * attempt)
            except Exception:
                logger.exception(
                    "Unexpected cancellation email error for ticket_id=%s; routing to DLQ.",
                    payload.ticket_id,
                )
                await message.reject(requeue=False)
                return

        logger.error(
            "Exhausted %d SMTP delivery attempts for ticket.cancelled "
            "ticket_id=%s; routing to DLQ.",
            self._max_retries,
            payload.ticket_id,
        )
        await message.reject(requeue=False)


class WaitlistSpotAvailableHandler:
    """Handles `waitlist.spot_available` messages with retries and manual ACK/DLQ."""

    def __init__(
        self,
        mailer: WaitlistMailerProtocol,
        *,
        max_retries: int = 3,
        retry_delay_seconds: float = 2.0,
    ) -> None:
        self._mailer = mailer
        self._max_retries = max(1, max_retries)
        self._retry_delay_seconds = max(0.0, retry_delay_seconds)

    async def handle(self, message: AbstractIncomingMessage) -> None:
        try:
            raw_json = message.body.decode("utf-8")
            payload = WaitlistSpotAvailablePayload.model_validate_json(raw_json)
        except (UnicodeDecodeError, ValidationError) as exc:
            logger.warning(
                "Rejecting malformed waitlist.spot_available payload to DLQ: %s",
                exc,
            )
            await message.reject(requeue=False)
            return

        for attempt in range(1, self._max_retries + 1):
            try:
                await self._mailer.send_waitlist_spot_available_email(payload)
                await message.ack()
                logger.info(
                    "Delivered waitlist spot-available email for entry_id=%s to=%s",
                    payload.waitlist_entry_id,
                    payload.attendee_email,
                )
                return
            except (aiosmtplib.SMTPException, OSError, TimeoutError) as exc:
                logger.warning(
                    "Transient SMTP error for waitlist entry_id=%s (attempt %d/%d): %s",
                    payload.waitlist_entry_id,
                    attempt,
                    self._max_retries,
                    exc,
                )
                if attempt < self._max_retries:
                    await asyncio.sleep(self._retry_delay_seconds * attempt)
            except Exception:
                logger.exception(
                    "Unexpected waitlist email error for entry_id=%s; routing to DLQ.",
                    payload.waitlist_entry_id,
                )
                await message.reject(requeue=False)
                return

        logger.error(
            "Exhausted %d SMTP delivery attempts for waitlist "
            "entry_id=%s; routing to DLQ.",
            self._max_retries,
            payload.waitlist_entry_id,
        )
        await message.reject(requeue=False)


class RabbitMQConsumer:
    """Manages RabbitMQ topology (topic exchange + DLX/DLQ), prefetch, and graceful shutdown."""

    def __init__(
        self,
        settings: Settings,
        handler: TicketIssuedHandler,
        exhibitor_handler: ExhibitorProvisionedHandler | None = None,
        cancelled_handler: TicketCancelledHandler | None = None,
        waitlist_handler: WaitlistSpotAvailableHandler | None = None,
    ) -> None:
        self._settings = settings
        self._handler = handler
        self._exhibitor_handler = exhibitor_handler
        self._cancelled_handler = cancelled_handler
        self._waitlist_handler = waitlist_handler
        self._connection: AbstractRobustConnection | None = None
        self._channel: AbstractChannel | None = None
        self._queue: AbstractQueue | None = None
        self._consumer_tag: str | None = None
        self._exhibitor_queue: AbstractQueue | None = None
        self._exhibitor_consumer_tag: str | None = None
        self._cancelled_queue: AbstractQueue | None = None
        self._cancelled_consumer_tag: str | None = None
        self._waitlist_queue: AbstractQueue | None = None
        self._waitlist_consumer_tag: str | None = None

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

        if self._exhibitor_handler is not None:
            ex_dlq = await self._channel.declare_queue(
                self._settings.rabbitmq_exhibitor_dlq,
                durable=True,
            )
            await ex_dlq.bind(
                dlx_exchange,
                routing_key=self._settings.rabbitmq_exhibitor_routing_key,
            )

            self._exhibitor_queue = await self._channel.declare_queue(
                self._settings.rabbitmq_exhibitor_queue,
                durable=True,
                arguments={
                    "x-dead-letter-exchange": self._settings.rabbitmq_dlx,
                    "x-dead-letter-routing-key": self._settings.rabbitmq_exhibitor_routing_key,
                },
            )
            await self._exhibitor_queue.bind(
                events_exchange,
                routing_key=self._settings.rabbitmq_exhibitor_routing_key,
            )

            self._exhibitor_consumer_tag = await self._exhibitor_queue.consume(
                self._exhibitor_handler.handle,
                no_ack=False,
            )
            logger.info(
                "Consuming queue=%s bound to %s/%s (DLX=%s -> DLQ=%s)",
                self._settings.rabbitmq_exhibitor_queue,
                self._settings.rabbitmq_exchange,
                self._settings.rabbitmq_exhibitor_routing_key,
                self._settings.rabbitmq_dlx,
                self._settings.rabbitmq_exhibitor_dlq,
            )

        if self._cancelled_handler is not None:
            cancel_dlq = await self._channel.declare_queue(
                self._settings.rabbitmq_ticket_cancelled_dlq,
                durable=True,
            )
            await cancel_dlq.bind(
                dlx_exchange,
                routing_key=self._settings.rabbitmq_ticket_cancelled_routing_key,
            )

            self._cancelled_queue = await self._channel.declare_queue(
                self._settings.rabbitmq_ticket_cancelled_queue,
                durable=True,
                arguments={
                    "x-dead-letter-exchange": self._settings.rabbitmq_dlx,
                    "x-dead-letter-routing-key": (
                        self._settings.rabbitmq_ticket_cancelled_routing_key
                    ),
                },
            )
            await self._cancelled_queue.bind(
                events_exchange,
                routing_key=self._settings.rabbitmq_ticket_cancelled_routing_key,
            )

            self._cancelled_consumer_tag = await self._cancelled_queue.consume(
                self._cancelled_handler.handle,
                no_ack=False,
            )
            logger.info(
                "Consuming queue=%s bound to %s/%s (DLX=%s -> DLQ=%s)",
                self._settings.rabbitmq_ticket_cancelled_queue,
                self._settings.rabbitmq_exchange,
                self._settings.rabbitmq_ticket_cancelled_routing_key,
                self._settings.rabbitmq_dlx,
                self._settings.rabbitmq_ticket_cancelled_dlq,
            )

        if self._waitlist_handler is not None:
            wl_dlq = await self._channel.declare_queue(
                self._settings.rabbitmq_waitlist_dlq,
                durable=True,
            )
            await wl_dlq.bind(
                dlx_exchange,
                routing_key=self._settings.rabbitmq_waitlist_routing_key,
            )

            self._waitlist_queue = await self._channel.declare_queue(
                self._settings.rabbitmq_waitlist_queue,
                durable=True,
                arguments={
                    "x-dead-letter-exchange": self._settings.rabbitmq_dlx,
                    "x-dead-letter-routing-key": self._settings.rabbitmq_waitlist_routing_key,
                },
            )
            await self._waitlist_queue.bind(
                events_exchange,
                routing_key=self._settings.rabbitmq_waitlist_routing_key,
            )

            self._waitlist_consumer_tag = await self._waitlist_queue.consume(
                self._waitlist_handler.handle,
                no_ack=False,
            )
            logger.info(
                "Consuming queue=%s bound to %s/%s (DLX=%s -> DLQ=%s)",
                self._settings.rabbitmq_waitlist_queue,
                self._settings.rabbitmq_exchange,
                self._settings.rabbitmq_waitlist_routing_key,
                self._settings.rabbitmq_dlx,
                self._settings.rabbitmq_waitlist_dlq,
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

        if self._exhibitor_queue is not None and self._exhibitor_consumer_tag is not None:
            try:
                await self._exhibitor_queue.cancel(self._exhibitor_consumer_tag)
            except Exception as exc:
                logger.warning("Failed to cancel exhibitor consumer tag cleanly: %s", exc)
            self._exhibitor_consumer_tag = None

        if self._cancelled_queue is not None and self._cancelled_consumer_tag is not None:
            try:
                await self._cancelled_queue.cancel(self._cancelled_consumer_tag)
            except Exception as exc:
                logger.warning("Failed to cancel ticket.cancelled consumer tag cleanly: %s", exc)
            self._cancelled_consumer_tag = None

        if self._waitlist_queue is not None and self._waitlist_consumer_tag is not None:
            try:
                await self._waitlist_queue.cancel(self._waitlist_consumer_tag)
            except Exception as exc:
                logger.warning("Failed to cancel waitlist consumer tag cleanly: %s", exc)
            self._waitlist_consumer_tag = None

        if self._channel is not None and not self._channel.is_closed:
            await self._channel.close()
        if self._connection is not None and not self._connection.is_closed:
            await self._connection.close()
        logger.info("RabbitMQ consumer stopped cleanly.")
