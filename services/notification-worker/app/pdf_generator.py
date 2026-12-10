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
        if ticket.pass_kind == "invitee":
            pdf.setTitle(f"Xhibia Official Invitation - {ticket.ticket_id}")
            header_subtitle = "OFFICIAL INVITATION // SCAN AT GATE"
        elif ticket.pass_kind == "staff":
            pdf.setTitle(f"Xhibia Exhibitor Staff Pass - {ticket.ticket_id}")
            header_subtitle = "EXHIBITOR STAFF PASS // SCAN AT GATE"
        else:
            pdf.setTitle(f"Xhibia Ticket - {ticket.ticket_id}")
            header_subtitle = "ADMISSION PASS // SCAN AT GATE"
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
        header_h = 20 * mm
        header_y = card_y + card_h - header_h
        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.roundRect(card_x, header_y, card_w, header_h, 6, stroke=0, fill=1)
        pdf.rect(card_x, header_y, card_w, 6, stroke=0, fill=1)

        pdf.setFillColor(colors.white)
        pdf.setFont("Helvetica-Bold", 16)
        pdf.drawString(card_x + 10 * mm, header_y + 7.5 * mm, "XHIBIA")
        pdf.setFont("Helvetica", 9)
        pdf.setFillColor(colors.HexColor("#94A3B8"))
        pdf.drawRightString(
            card_x + card_w - 10 * mm,
            header_y + 8.5 * mm,
            header_subtitle,
        )

        # Divider between details and QR section.
        divider_x = card_x + card_w - 64 * mm
        left_x = card_x + 10 * mm
        left_max_w = (divider_x - 6 * mm) - left_x

        # Prominent uppercase badge pill/banner (badge_label -> fallback to ticket_type_name).
        badge_text = ticket.display_badge_label.upper()[:32]
        pill_h = 8.5 * mm
        pill_y = header_y - 12.5 * mm
        pdf.setFont("Helvetica-Bold", 11)
        badge_text_w = pdf.stringWidth(badge_text, "Helvetica-Bold", 11)
        pill_w = min(left_max_w, max(24 * mm, badge_text_w + 10 * mm))

        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.roundRect(left_x, pill_y, pill_w, pill_h, 3, stroke=0, fill=1)
        pdf.setFillColor(colors.white)
        pdf.drawString(left_x + 5 * mm, pill_y + 2.6 * mm, badge_text)

        # Secondary tier name, host/exhibitor attribution, and optional section line.
        meta_parts: list[str] = []
        if ticket.pass_kind == "invitee" and ticket.invited_by:
            meta_parts.append(f"You are invited by {ticket.invited_by[:36]}")
        elif ticket.pass_kind == "staff" and ticket.invited_by:
            meta_parts.append(f"EXHIBITOR: {ticket.invited_by[:36]}")
        elif ticket.badge_label and ticket.badge_label.lower() != ticket.ticket_type_name.lower():
            meta_parts.append(ticket.ticket_type_name[:34])
        if ticket.section:
            meta_parts.append(f"SECTION: {ticket.section[:36]}")

        cursor_y = pill_y - 5.5 * mm
        if meta_parts:
            pdf.setFillColor(colors.HexColor("#334155"))
            pdf.setFont("Helvetica-Bold", 8.5)
            pdf.drawString(left_x, cursor_y, "  |  ".join(meta_parts)[:64])
            cursor_y -= 11 * mm
        else:
            cursor_y -= 5 * mm

        self._draw_field(pdf, left_x, cursor_y, "ATTENDEE", ticket.attendee_name[:44])

        cursor_y -= 12 * mm
        self._draw_field(pdf, left_x, cursor_y, "EMAIL", str(ticket.attendee_email)[:46])

        cursor_y -= 12 * mm
        self._draw_field(pdf, left_x, cursor_y, "TICKET ID", str(ticket.ticket_id))

        cursor_y -= 12 * mm
        self._draw_field(pdf, left_x, cursor_y, "EVENT ID", str(ticket.event_id))

        cursor_y -= 12 * mm
        issued_label = ticket.issued_at.astimezone(UTC).strftime("%Y-%m-%d %H:%M UTC")
        self._draw_field(pdf, left_x, cursor_y, "ISSUED AT", issued_label)

        if ticket.perks:
            cursor_y -= 11 * mm
            self._draw_perks(pdf, left_x, cursor_y, left_max_w, ticket.perks)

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
        pdf.drawString(x, y + 3.8 * mm, label)

        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.setFont("Helvetica", 9.5)
        pdf.drawString(x, y, value)

    @staticmethod
    def _draw_perks(
        pdf: canvas.Canvas,
        x: float,
        y: float,
        max_width: float,
        perks: list[str],
    ) -> None:
        pdf.setFillColor(colors.HexColor("#64748B"))
        pdf.setFont("Helvetica-Bold", 7)
        pdf.drawString(x, y + 3.8 * mm, "INCLUDED PERKS")

        pdf.setFillColor(colors.HexColor("#0F172A"))
        pdf.setFont("Helvetica", 8)

        lines: list[str] = []
        current = ""
        for idx, perk in enumerate(perks):
            segment = f"• {perk}"
            candidate = f"{current}   {segment}" if current else segment
            if pdf.stringWidth(candidate, "Helvetica", 8) <= max_width:
                current = candidate
            else:
                if current:
                    lines.append(current)
                if len(lines) == 1:
                    remaining = len(perks) - idx
                    if pdf.stringWidth(segment, "Helvetica", 8) <= max_width:
                        current = segment
                    else:
                        current = f"+{remaining} more"
                        break
                else:
                    remaining = len(perks) - idx
                    lines[-1] = f"{lines[-1]}  (+{remaining} more)"
                    current = ""
                    break

        if current and len(lines) < 2:
            lines.append(current)

        for row_idx, line in enumerate(lines[:2]):
            pdf.drawString(x, y - (row_idx * 4.2 * mm), line)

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
