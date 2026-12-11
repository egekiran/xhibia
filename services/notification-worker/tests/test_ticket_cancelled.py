from __future__ import annotations

import json
from datetime import UTC, datetime
from uuid import uuid4

import aiosmtplib

from app.config import Settings
from app.consumer import TicketCancelledHandler
from app.mailer import TicketMailer
from app.schemas import TicketCancelledPayload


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


class SpyCancelledMailer:
    def __init__(self, *, fail_times: int = 0) -> None:
        self.fail_times = fail_times
        self.attempts = 0
        self.calls: list[TicketCancelledPayload] = []

    async def send_ticket_cancelled_email(self, payload: TicketCancelledPayload) -> None:
        self.attempts += 1
        if self.attempts <= self.fail_times:
            raise aiosmtplib.SMTPConnectError("Simulated transient SMTP error")
        self.calls.append(payload)


def test_ticket_cancelled_email_with_refund_includes_amount_and_refund_id() -> None:
    payload = TicketCancelledPayload(
        ticket_id=uuid4(),
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="VIP Paid Pass",
        attendee_name="Ada Lovelace",
        attendee_email="ada@xhibia.test",
        refunded_amount_minor=20000,
        currency="TRY",
        refund_id="re_abc123456",
        reason="Schedule conflict",
        cancelled_at=datetime.now(UTC),
    )

    msg = TicketMailer(Settings())._build_ticket_cancelled_message(payload)
    assert msg["To"] == "ada@xhibia.test"
    assert "Refund" in msg["Subject"]

    plain_part = msg.get_body(preferencelist=("plain",))
    html_part = msg.get_body(preferencelist=("html",))
    assert plain_part is not None and html_part is not None

    plain = plain_part.get_content()
    html_text = html_part.get_content()

    assert "200.00 TRY" in plain
    assert "re_abc123456" in plain
    assert "Schedule conflict" in plain
    assert "200.00 TRY" in html_text
    assert "re_abc123456" in html_text


def test_ticket_cancelled_email_without_refund_omits_refund_details() -> None:
    payload = TicketCancelledPayload(
        ticket_id=uuid4(),
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="Free Visitor Pass",
        attendee_name="Grace Hopper",
        attendee_email="grace@xhibia.test",
        refunded_amount_minor=0,
        currency="TRY",
        refund_id=None,
        reason=None,
    )

    msg = TicketMailer(Settings())._build_ticket_cancelled_message(payload)
    assert "Refund" not in msg["Subject"]

    plain_part = msg.get_body(preferencelist=("plain",))
    assert plain_part is not None
    plain = plain_part.get_content()

    assert "Free Visitor Pass" in plain
    assert "Refund Amount" not in plain
    assert "Refund ID" not in plain


async def test_ticket_cancelled_handler_acks_and_retries_transient_smtp() -> None:
    mailer = SpyCancelledMailer(fail_times=1)
    handler = TicketCancelledHandler(mailer=mailer, max_retries=3, retry_delay_seconds=0.0)
    body = json.dumps(
        {
            "event_type": "ticket.cancelled",
            "ticket_id": str(uuid4()),
            "event_id": str(uuid4()),
            "ticket_type_id": str(uuid4()),
            "ticket_type_name": "VIP Paid Pass",
            "attendee_name": "Alan Turing",
            "attendee_email": "alan@xhibia.test",
            "refunded_amount_minor": 15000,
            "currency": "TRY",
            "refund_id": "re_987654",
            "reason": "Unable to attend",
        }
    ).encode("utf-8")
    msg = FakeIncomingMessage(body)

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is True
    assert msg.rejected is False
    assert mailer.attempts == 2
    assert len(mailer.calls) == 1
    assert mailer.calls[0].refund_id == "re_987654"


async def test_ticket_cancelled_handler_dead_letters_invalid_payload() -> None:
    mailer = SpyCancelledMailer()
    handler = TicketCancelledHandler(mailer=mailer, max_retries=2, retry_delay_seconds=0.0)
    msg = FakeIncomingMessage(b'{"event_type":"ticket.cancelled","attendee_email":"invalid"}')

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is False
    assert msg.rejected is True
    assert msg.requeue_arg is False
    assert mailer.attempts == 0
