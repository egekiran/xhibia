from __future__ import annotations

from datetime import UTC
from io import BytesIO

import qrcode
from reportlab.lib import colors
from reportlab.lib.pagesizes import A5, landscape
from reportlab.lib.units import mm
from reportlab.lib.utils import ImageReader
from reportlab.pdfgen import canvas

from app.schemas import TicketIssuedPayload


class TicketPdfGenerator:
    """Generates a minimalist, scannable PDF event pass with an embedded QR code."""

    def generate(self, ticket: TicketIssuedPayload) -> bytes:
        qr_buffer = self._render_qr_png(ticket.qr_token)
        pdf_buffer = BytesIO()

        page_width, page_height = landscape(A5)
        pdf = canvas.Canvas(pdf_buffer, pagesize=(page_width, page_height))
        pdf.setTitle(f"Xhibia Ticket - {ticket.ticket_id}")
        pdf.setAuthor("Xhibia Platform")

        # Background card & border.
        margin = 10 * mm
        card_x = margin
        card_y = margin
        card_w = page_width - (2 * margin)
        card_h = page_height - (2 * margin)

        pdf.setFillColor(colors.HexColor("#FFFFFF"))
        pdf.setStrokeColor(colors.HexColor("#E2E8F0"))
        pdf.setLineWidth(1)
        pdf.roundRect(card_x, card_y, card_w, card_h, 6, stroke=1, fill=1)

        # Header band.
        header_h = 22 * mm
        header_y = card_y + card_h - header_h
        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.roundRect(card_x, header_y, card_w, header_h, 6, stroke=0, fill=1)
        pdf.rect(card_x, header_y, card_w, 6, stroke=0, fill=1)

        pdf.setFillColor(colors.white)
        pdf.setFont("Helvetica-Bold", 16)
        pdf.drawString(card_x + 10 * mm, header_y + 9 * mm, "XHIBIA")
        pdf.setFont("Helvetica", 9)
        pdf.setFillColor(colors.HexColor("#94A3B8"))
        pdf.drawRightString(
            card_x + card_w - 10 * mm,
            header_y + 10 * mm,
            "ADMISSION PASS // SCAN AT GATE",
        )

        # Left column: attendee and ticket metadata.
        left_x = card_x + 10 * mm
        cursor_y = header_y - 12 * mm

        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.setFont("Helvetica-Bold", 14)
        pdf.drawString(left_x, cursor_y, ticket.ticket_type_name[:42])

        cursor_y -= 10 * mm
        self._draw_field(pdf, left_x, cursor_y, "ATTENDEE", ticket.attendee_name[:44])

        cursor_y -= 14 * mm
        self._draw_field(pdf, left_x, cursor_y, "EMAIL", str(ticket.attendee_email)[:46])

        cursor_y -= 14 * mm
        self._draw_field(pdf, left_x, cursor_y, "TICKET ID", str(ticket.ticket_id))

        cursor_y -= 14 * mm
        self._draw_field(pdf, left_x, cursor_y, "EVENT ID", str(ticket.event_id))

        cursor_y -= 14 * mm
        issued_label = ticket.issued_at.astimezone(UTC).strftime("%Y-%m-%d %H:%M UTC")
        self._draw_field(pdf, left_x, cursor_y, "ISSUED AT", issued_label)

        # Divider between details and QR section.
        divider_x = card_x + card_w - 64 * mm
        pdf.setStrokeColor(colors.HexColor("#E2E8F0"))
        pdf.setDash(3, 3)
        pdf.line(divider_x, card_y + 8 * mm, divider_x, header_y - 6 * mm)
        pdf.setDash()

        # Right column: QR code image and token reference.
        qr_size = 46 * mm
        qr_x = divider_x + 9 * mm
        qr_y = card_y + (card_h - header_h - qr_size) / 2 + 4 * mm

        pdf.drawImage(
            ImageReader(qr_buffer),
            qr_x,
            qr_y,
            width=qr_size,
            height=qr_size,
            preserveAspectRatio=True,
            mask="auto",
        )

        pdf.setFillColor(colors.HexColor("#475569"))
        pdf.setFont("Courier", 6.5)
        token_preview = ticket.qr_token if len(ticket.qr_token) <= 32 else ticket.qr_token[:32]
        pdf.drawCentredString(qr_x + qr_size / 2, qr_y - 5 * mm, token_preview)

        pdf.setFont("Helvetica", 7)
        pdf.setFillColor(colors.HexColor("#64748B"))
        pdf.drawCentredString(
            qr_x + qr_size / 2,
            qr_y - 10 * mm,
            "Present this QR at kiosk check-in",
        )

        pdf.showPage()
        pdf.save()
        return pdf_buffer.getvalue()

    @staticmethod
    def _draw_field(
        pdf: canvas.Canvas,
        x: float,
        y: float,
        label: str,
        value: str,
    ) -> None:
        pdf.setFillColor(colors.HexColor("#64748B"))
        pdf.setFont("Helvetica-Bold", 7)
        pdf.drawString(x, y + 4 * mm, label)

        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.setFont("Helvetica", 10)
        pdf.drawString(x, y, value)

    @staticmethod
    def _render_qr_png(qr_token: str) -> BytesIO:
        qr = qrcode.QRCode(
            version=None,
            error_correction=qrcode.constants.ERROR_CORRECT_M,
            box_size=8,
            border=2,
        )
        qr.add_data(qr_token)
        qr.make(fit=True)
        image = qr.make_image(fill_color="black", back_color="white")

        buf = BytesIO()
        image.save(buf, format="PNG")
        buf.seek(0)
        return buf
