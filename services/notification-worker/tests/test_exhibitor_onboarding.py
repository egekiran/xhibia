from __future__ import annotations

import json
from uuid import uuid4

import aiosmtplib

from app.config import Settings
from app.consumer import ExhibitorProvisionedHandler
from app.mailer import TicketMailer
from app.schemas import ExhibitorProvisionedPayload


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


class SpyExhibitorMailer:
    def __init__(self, *, fail_times: int = 0) -> None:
        self.fail_times = fail_times
        self.attempts = 0
        self.calls: list[ExhibitorProvisionedPayload] = []

    async def send_exhibitor_onboarding_email(
        self, payload: ExhibitorProvisionedPayload
    ) -> None:
        self.attempts += 1
        if self.attempts <= self.fail_times:
            raise aiosmtplib.SMTPConnectError("Simulated transient SMTP outage")
        self.calls.append(payload)


def test_exhibitor_onboarding_email_for_new_account_includes_temp_password_and_portal_name() -> (
    None
):
    payload = ExhibitorProvisionedPayload(
        event_id=uuid4(),
        event_title="Xhibia Polyglot Expo 2027",
        company_name="Nova Robotics",
        email="booth@novarobotics.io",
        booth_number="A12",
        staff_quota=8,
        invitee_quota=25,
        is_new_account=True,
        temporary_password="TempPass99!a",
    )

    msg = TicketMailer(Settings())._build_exhibitor_onboarding_message(payload)
    assert msg["To"] == "booth@novarobotics.io"
    assert "Exhibition Portal" in msg["Subject"]
    assert "Xhibia Polyglot Expo 2027" in msg["Subject"]

    plain_part = msg.get_body(preferencelist=("plain",))
    html_part = msg.get_body(preferencelist=("html",))
    assert plain_part is not None and html_part is not None

    plain = plain_part.get_content()
    html_text = html_part.get_content()

    assert "Exhibition Portal" in plain
    assert "Booth Number: A12" in plain
    assert "Staff Pass Quota: 8" in plain
    assert "Guest Invitee Quota: 25" in plain
    assert "TempPass99!a" in plain
    assert "Exhibition Portal" in html_text
    assert "TempPass99!a" in html_text


def test_exhibitor_onboarding_email_for_existing_account_omits_temp_password() -> None:
    payload = ExhibitorProvisionedPayload(
        event_id=uuid4(),
        event_title="Xhibia Polyglot Expo 2027",
        company_name="Existing Partner",
        email="existing@partner.io",
        booth_number=None,
        staff_quota=5,
        invitee_quota=10,
        is_new_account=False,
    )

    msg = TicketMailer(Settings())._build_exhibitor_onboarding_message(payload)
    plain_part = msg.get_body(preferencelist=("plain",))
    assert plain_part is not None
    plain = plain_part.get_content()

    assert "Exhibition Portal" in plain
    assert "existing account" in plain
    assert "Temporary Password" not in plain


async def test_exhibitor_handler_acks_valid_message_and_retries_transient_smtp() -> None:
    mailer = SpyExhibitorMailer(fail_times=1)
    handler = ExhibitorProvisionedHandler(
        mailer=mailer,
        max_retries=3,
        retry_delay_seconds=0.0,
    )
    body = json.dumps(
        {
            "event_type": "exhibitor.account_provisioned",
            "event_id": str(uuid4()),
            "event_title": "Xhibia Expo",
            "company_name": "Atlas Corp",
            "email": "atlas@example.com",
            "booth_number": "B05",
            "staff_quota": 6,
            "invitee_quota": 15,
            "is_new_account": True,
            "temporary_password": "Secret123!Aa",
        }
    ).encode("utf-8")
    msg = FakeIncomingMessage(body)

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is True
    assert msg.rejected is False
    assert mailer.attempts == 2
    assert len(mailer.calls) == 1


async def test_exhibitor_handler_dead_letters_invalid_payload() -> None:
    mailer = SpyExhibitorMailer()
    handler = ExhibitorProvisionedHandler(mailer=mailer, max_retries=2, retry_delay_seconds=0.0)
    msg = FakeIncomingMessage(b'{"event_type":"exhibitor.account_provisioned","email":"bad"}')

    await handler.handle(msg)  # type: ignore[arg-type]

    assert msg.acked is False
    assert msg.rejected is True
    assert msg.requeue_arg is False
    assert mailer.attempts == 0
