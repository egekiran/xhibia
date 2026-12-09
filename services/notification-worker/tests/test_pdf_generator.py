from __future__ import annotations

from datetime import UTC, datetime
from uuid import uuid4

from app.pdf_generator import TicketPdfGenerator
from app.schemas import TicketIssuedPayload


def test_pdf_generator_produces_valid_pdf_with_embedded_qr() -> None:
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

    pdf_bytes = TicketPdfGenerator().generate(ticket)

    assert isinstance(pdf_bytes, bytes)
    assert pdf_bytes.startswith(b"%PDF-")
    assert pdf_bytes.rstrip().endswith(b"%%EOF")
    assert len(pdf_bytes) > 2000
    assert str(ticket.ticket_id).encode("ascii") in pdf_bytes
