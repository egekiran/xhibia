from __future__ import annotations

import json
from datetime import UTC, datetime
from uuid import uuid4

import aiosmtplib

from app.consumer import TicketIssuedHandler
from app.pdf_generator import TicketPdfGenerator
from app.schemas import TicketIssuedPayload


class FakeIncomingMessage:
    def __init__(self, body: bytes) -> None:
        self.body = body
        self.acked = False
        self.rejected = False
        self.requeue_arg: bool | None = None

    async def ack(self, multiple: bool = False) -> None:
        self.acked = True

    async def reject(self, requeue: bool = False) -> None:
        self.rejected = True
        self.requeue_arg = requeue


class SpyMailer:
    def __init__(self, *, fail_times: int = 0) -> None:
        self.fail_times = fail_times
        self.calls: list[tuple[TicketIssuedPayload, bytes]] = []
        self.attempts = 0

    async def send_ticket_email(self, ticket: TicketIssuedPayload, pdf_bytes: bytes) -> None:
        self.attempts += 1
        if self.attempts <= self.fail_times:
            raise aiosmtplib.SMTPConnectError("Simulated transient SMTP outage")
        self.calls.append((ticket, pdf_bytes))


def _valid_payload_bytes() -> bytes:
    return json.dumps(
        {
            "event_type": "ticket.issued",
            "ticket_id": str(uuid4()),
            "event_id": str(uuid4()),
            "ticket_type_id": str(uuid4()),
            "ticket_type_name": "General Admission",
            "section": "Block A",
            "perks": ["Fast Track"],
            "badge_label": "Visitor",
            "user_id": str(uuid4()),
            "attendee_name": "Grace Hopper",
            "attendee_email": "grace@xhibia.local",
            "qr_token": "xhb_1234567890abcdef_fedcba0987654321",
            "issued_at": datetime.now(UTC).isoformat(),
        }
    ).encode("utf-8")


async def test_handler_acks_valid_message_after_pdf_and_email_delivery() -> None:
    mailer = SpyMailer()
    handler = TicketIssuedHandler(
        pdf_generator=TicketPdfGenerator(),
        mailer=mailer,
        max_retries=2,
        retry_delay_seconds=0.0,
    )
    msg = FakeIncomingMessage(_valid_payload_bytes())

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is True
    assert msg.rejected is False
    assert len(mailer.calls) == 1
    ticket, pdf_bytes = mailer.calls[0]
    assert ticket.attendee_email == "grace@xhibia.local"
    assert pdf_bytes.startswith(b"%PDF-")


async def test_handler_rejects_malformed_json_to_dlq_without_requeue() -> None:
    mailer = SpyMailer()
    handler = TicketIssuedHandler(
        pdf_generator=TicketPdfGenerator(),
        mailer=mailer,
        max_retries=2,
        retry_delay_seconds=0.0,
    )
    msg = FakeIncomingMessage(b"{not valid json")

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is False
    assert msg.rejected is True
    assert msg.requeue_arg is False
    assert mailer.attempts == 0


async def test_handler_rejects_schema_invalid_payload_to_dlq() -> None:
    mailer = SpyMailer()
    handler = TicketIssuedHandler(
        pdf_generator=TicketPdfGenerator(),
        mailer=mailer,
        max_retries=2,
        retry_delay_seconds=0.0,
    )
    bad_payload = json.dumps({"event_type": "ticket.issued", "attendee_email": "not-an-email"})
    msg = FakeIncomingMessage(bad_payload.encode("utf-8"))

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is False
    assert msg.rejected is True
    assert msg.requeue_arg is False
    assert mailer.attempts == 0


async def test_handler_retries_transient_smtp_error_and_acks_on_recovery() -> None:
    mailer = SpyMailer(fail_times=1)
    handler = TicketIssuedHandler(
        pdf_generator=TicketPdfGenerator(),
        mailer=mailer,
        max_retries=3,
        retry_delay_seconds=0.0,
    )
    msg = FakeIncomingMessage(_valid_payload_bytes())

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is True
    assert msg.rejected is False
    assert mailer.attempts == 2
    assert len(mailer.calls) == 1


async def test_handler_routes_to_dlq_after_exhausting_smtp_retries() -> None:
    mailer = SpyMailer(fail_times=5)
    handler = TicketIssuedHandler(
        pdf_generator=TicketPdfGenerator(),
        mailer=mailer,
        max_retries=2,
        retry_delay_seconds=0.0,
    )
    msg = FakeIncomingMessage(_valid_payload_bytes())

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is False
    assert msg.rejected is True
    assert msg.requeue_arg is False
    assert mailer.attempts == 2
