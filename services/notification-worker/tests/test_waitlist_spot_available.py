from __future__ import annotations

import json
from uuid import uuid4

import aiosmtplib

from app.config import Settings
from app.consumer import WaitlistSpotAvailableHandler
from app.mailer import TicketMailer
from app.schemas import WaitlistSpotAvailablePayload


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


class SpyWaitlistMailer:
    def __init__(self, *, fail_times: int = 0) -> None:
        self.fail_times = fail_times
        self.attempts = 0
        self.calls: list[WaitlistSpotAvailablePayload] = []

    async def send_waitlist_spot_available_email(
        self, payload: WaitlistSpotAvailablePayload
    ) -> None:
        self.attempts += 1
        if self.attempts <= self.fail_times:
            raise aiosmtplib.SMTPConnectError("Simulated transient SMTP error")
        self.calls.append(payload)


def test_waitlist_spot_available_email_renders_tier_and_reference() -> None:
    entry_id = uuid4()
    payload = WaitlistSpotAvailablePayload(
        waitlist_entry_id=entry_id,
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="VIP Paid Pass",
        attendee_name="User B",
        attendee_email="userb@xhibia.test",
    )

    msg = TicketMailer(Settings())._build_waitlist_spot_available_message(payload)
    assert msg["To"] == "userb@xhibia.test"
    assert "VIP Paid Pass" in msg["Subject"]

    plain_part = msg.get_body(preferencelist=("plain",))
    html_part = msg.get_body(preferencelist=("html",))
    assert plain_part is not None and html_part is not None

    plain = plain_part.get_content()
    html_text = html_part.get_content()

    assert "User B" in plain
    assert "VIP Paid Pass" in plain
    assert str(entry_id) in plain
    assert "VIP Paid Pass" in html_text
    assert str(entry_id) in html_text


async def test_waitlist_handler_acks_and_retries_transient_smtp() -> None:
    mailer = SpyWaitlistMailer(fail_times=1)
    handler = WaitlistSpotAvailableHandler(mailer=mailer, max_retries=3, retry_delay_seconds=0.0)
    body = json.dumps(
        {
            "event_type": "waitlist.spot_available",
            "waitlist_entry_id": str(uuid4()),
            "event_id": str(uuid4()),
            "ticket_type_id": str(uuid4()),
            "ticket_type_name": "Limited Pass",
            "attendee_name": "Ada Lovelace",
            "attendee_email": "ada@xhibia.test",
        }
    ).encode("utf-8")
    msg = FakeIncomingMessage(body)

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is True
    assert msg.rejected is False
    assert mailer.attempts == 2
    assert len(mailer.calls) == 1
    assert mailer.calls[0].ticket_type_name == "Limited Pass"


async def test_waitlist_handler_dead_letters_invalid_payload() -> None:
    mailer = SpyWaitlistMailer()
    handler = WaitlistSpotAvailableHandler(mailer=mailer, max_retries=2, retry_delay_seconds=0.0)
    msg = FakeIncomingMessage(b'{"event_type":"waitlist.spot_available","attendee_email":"bad"}')

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is False
    assert msg.rejected is True
    assert msg.requeue_arg is False
    assert mailer.attempts == 0
