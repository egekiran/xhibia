from __future__ import annotations

import base64
import re
import zlib
from datetime import UTC, datetime
from uuid import uuid4

from app.config import Settings
from app.mailer import TicketMailer
from app.pdf_generator import TicketPdfGenerator
from app.schemas import TicketIssuedPayload


def _extract_pdf_text_streams(pdf_bytes: bytes) -> bytes:
    """Decompress ASCII85+FlateDecode or FlateDecode content streams to assert drawn text."""
    chunks: list[bytes] = [pdf_bytes]
    for raw_stream in re.findall(rb"stream[\r\n]+(.*?)endstream", pdf_bytes, flags=re.DOTALL):
        data = raw_stream.strip()
        if data.endswith(b"~>"):
            try:
                data = base64.a85decode(data[:-2], adobe=False)
            except ValueError:
                pass
        try:
            chunks.append(zlib.decompress(data))
        except zlib.error:
            chunks.append(data)
    return b"\n".join(chunks)


def test_pdf_generator_produces_valid_pdf_with_embedded_qr_and_fallback_label() -> None:
    ticket = TicketIssuedPayload(
        event_type="ticket.issued",
        ticket_id=uuid4(),
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="VIP All-Access Pass",
        user_id=uuid4(),
        attendee_name="Ada Lovelace",
        attendee_email="ada@xhibia.local",
        qr_token="xhb_9f8e7d6c5b4a3210_abcdef1234567890",
        issued_at=datetime.now(UTC),
    )

    assert ticket.badge_label is None
    assert ticket.section is None
    assert ticket.perks == []
    assert ticket.display_badge_label == "VIP All-Access Pass"

    pdf_bytes = TicketPdfGenerator().generate(ticket)
    decoded = _extract_pdf_text_streams(pdf_bytes)

    assert isinstance(pdf_bytes, bytes)
    assert pdf_bytes.startswith(b"%PDF-")
    assert pdf_bytes.rstrip().endswith(b"%%EOF")
    assert len(pdf_bytes) > 2000
    assert str(ticket.ticket_id).encode("ascii") in pdf_bytes
    assert b"VIP ALL-ACCESS PASS" in decoded


def test_pdf_generator_renders_badge_label_section_and_perks() -> None:
    ticket = TicketIssuedPayload(
        event_type="ticket.issued",
        ticket_id=uuid4(),
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="Front Row Experience",
        section="Front Stage",
        perks=["VIP Lounge", "Fast Track", "Complimentary Drink"],
        badge_label="VIP",
        user_id=uuid4(),
        attendee_name="Grace Hopper",
        attendee_email="grace@xhibia.local",
        qr_token="xhb_1122334455667788_aabbccddeeff0011",
        issued_at=datetime.now(UTC),
    )

    assert ticket.display_badge_label == "VIP"

    pdf_bytes = TicketPdfGenerator().generate(ticket)
    decoded = _extract_pdf_text_streams(pdf_bytes)

    assert pdf_bytes.startswith(b"%PDF-")
    assert b"(VIP)" in decoded
    assert b"SECTION: Front Stage" in decoded
    assert b"VIP Lounge" in decoded
    assert b"Fast Track" in decoded


def test_ticket_issued_payload_supports_legacy_messages_without_segment_fields() -> None:
    ticket = TicketIssuedPayload.model_validate(
        {
            "event_type": "ticket.issued",
            "ticket_id": str(uuid4()),
            "event_id": str(uuid4()),
            "ticket_type_id": str(uuid4()),
            "user_id": str(uuid4()),
            "attendee_name": "Legacy Visitor",
            "attendee_email": "legacy@xhibia.local",
            "qr_token": "xhb_legacy_token",
            "issued_at": datetime.now(UTC).isoformat(),
        }
    )

    assert ticket.ticket_type_name == "General Admission"
    assert ticket.display_badge_label == "General Admission"
    assert ticket.section is None
    assert ticket.perks == []
    assert ticket.badge_label is None
    assert ticket.pass_kind == "standard"
    assert ticket.invited_by is None


def test_official_invitation_formatting_for_invitee_pdf_and_email() -> None:
    ticket = TicketIssuedPayload(
        event_type="ticket.issued",
        ticket_id=uuid4(),
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="Exhibitor Guest Invitation",
        badge_label="Guest",
        pass_kind="invitee",
        invited_by="Nova Robotics",
        user_id=uuid4(),
        attendee_name="Leyla Guest",
        attendee_email="leyla@partner.io",
        qr_token="xhb_invitee_qr_token_001",
        issued_at=datetime.now(UTC),
    )

    pdf_bytes = TicketPdfGenerator().generate(ticket)
    decoded = _extract_pdf_text_streams(pdf_bytes)

    assert b"OFFICIAL INVITATION // SCAN AT GATE" in decoded
    assert b"You are invited by Nova Robotics" in decoded
    assert b"(GUEST)" in decoded

    mailer = TicketMailer(Settings())
    msg = mailer._build_message(ticket, pdf_bytes)
    assert msg["Subject"] == "Official Invitation from Nova Robotics — Xhibia"
    plain_body = msg.get_body(preferencelist=("plain",))
    assert plain_body is not None
    assert "You are invited by Nova Robotics" in plain_body.get_content()


def test_exhibitor_staff_pass_formatting_for_staff_pdf_and_email() -> None:
    ticket = TicketIssuedPayload(
        event_type="ticket.issued",
        ticket_id=uuid4(),
        event_id=uuid4(),
        ticket_type_id=uuid4(),
        ticket_type_name="Exhibitor Staff Pass",
        badge_label="Exhibitor",
        pass_kind="staff",
        invited_by="Nova Robotics",
        user_id=uuid4(),
        attendee_name="Emre Staff",
        attendee_email="emre@nova.io",
        qr_token="xhb_staff_qr_token_001",
        issued_at=datetime.now(UTC),
    )

    pdf_bytes = TicketPdfGenerator().generate(ticket)
    decoded = _extract_pdf_text_streams(pdf_bytes)

    assert b"EXHIBITOR STAFF PASS // SCAN AT GATE" in decoded
    assert b"EXHIBITOR: Nova Robotics" in decoded
    assert b"(EXHIBITOR)" in decoded

    mailer = TicketMailer(Settings())
    msg = mailer._build_message(ticket, pdf_bytes)
    assert msg["Subject"] == "Exhibitor Staff Pass — Nova Robotics"
    plain_body = msg.get_body(preferencelist=("plain",))
    assert plain_body is not None
    assert "exhibitor staff pass for Nova Robotics" in plain_body.get_content()
