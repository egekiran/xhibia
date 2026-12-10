from __future__ import annotations

import html
from datetime import UTC
from email.message import EmailMessage
from email.utils import formataddr

import aiosmtplib

from app.config import Settings
from app.schemas import TicketIssuedPayload


class TicketMailer:
    """Delivers HTML + plain-text ticket emails with attached PDF passes via async SMTP."""

    def __init__(self, settings: Settings) -> None:
        self._settings = settings

    async def send_ticket_email(self, ticket: TicketIssuedPayload, pdf_bytes: bytes) -> None:
        message = self._build_message(ticket, pdf_bytes)

        send_kwargs: dict[str, object] = {
            "hostname": self._settings.smtp_host,
            "port": self._settings.smtp_port,
            "timeout": self._settings.smtp_timeout_seconds,
            "use_tls": self._settings.smtp_use_tls,
            "start_tls": self._settings.smtp_start_tls,
        }
        if self._settings.smtp_username:
            send_kwargs["username"] = self._settings.smtp_username
            send_kwargs["password"] = self._settings.smtp_password

        await aiosmtplib.send(message, **send_kwargs)

    def _build_message(self, ticket: TicketIssuedPayload, pdf_bytes: bytes) -> EmailMessage:
        msg = EmailMessage()
        msg["From"] = formataddr((self._settings.smtp_from_name, self._settings.smtp_from_email))
        msg["To"] = str(ticket.attendee_email)
        msg["Subject"] = f"Your Xhibia Ticket — {ticket.ticket_type_name}"

        issued_at_str = ticket.issued_at.astimezone(UTC).strftime("%Y-%m-%d %H:%M UTC")

        section_plain = f"Section: {ticket.section}\n" if ticket.section else ""
        badge_plain = f"Badge: {ticket.display_badge_label}\n"
        perks_plain = (
            f"Perks: {', '.join(ticket.perks)}\n" if ticket.perks else ""
        )

        plain_body = (
            f"Hello {ticket.attendee_name},\n\n"
            f"Your ticket ({ticket.ticket_type_name}) has been issued.\n"
            f"{badge_plain}"
            f"{section_plain}"
            f"{perks_plain}"
            f"Ticket ID: {ticket.ticket_id}\n"
            f"Event ID: {ticket.event_id}\n"
            f"Issued At: {issued_at_str}\n\n"
            "Your scannable QR admission pass is attached as a PDF.\n"
            "Please present it at the event check-in kiosk.\n\n"
            "— Xhibia Platform\n"
        )
        msg.set_content(plain_body)

        safe_name = html.escape(ticket.attendee_name)
        safe_type = html.escape(ticket.ticket_type_name)
        safe_badge = html.escape(ticket.display_badge_label)
        safe_ticket_id = html.escape(str(ticket.ticket_id))
        safe_event_id = html.escape(str(ticket.event_id))
        section_row = (
            f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Section</td>
            <td style="padding: 6px 0; font-weight: 600;">{html.escape(ticket.section)}</td>
          </tr>"""
            if ticket.section
            else ""
        )
        perks_row = (
            f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Perks</td>
            <td style="padding: 6px 0;">{html.escape(', '.join(ticket.perks))}</td>
          </tr>"""
            if ticket.perks
            else ""
        )

        html_body = f"""<!DOCTYPE html>
<html lang="en">
  <body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
               color: #0f172a; margin: 0; padding: 24px; background-color: #f8fafc;">
    <div style="max-width: 560px; margin: 0 auto; background: #ffffff;
                border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
      <div style="background: #0f172a; color: #ffffff; padding: 20px 24px;">
        <h1 style="margin: 0; font-size: 18px; letter-spacing: 0.08em;">XHIBIA</h1>
        <p style="margin: 4px 0 0; font-size: 12px; color: #94a3b8;">
          ADMISSION PASS CONFIRMATION
        </p>
      </div>
      <div style="padding: 24px;">
        <p style="margin-top: 0;">Hello <strong>{safe_name}</strong>,</p>
        <p>Your ticket has been issued and your scannable QR pass is attached as a PDF.</p>
        <table style="width: 100%; border-collapse: collapse; margin: 16px 0; font-size: 14px;">
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Ticket Type</td>
            <td style="padding: 6px 0; font-weight: 600;">{safe_type}</td>
          </tr>
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Badge</td>
            <td style="padding: 6px 0; font-weight: 600;">{safe_badge}</td>
          </tr>{section_row}{perks_row}
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Ticket ID</td>
            <td style="padding: 6px 0; font-family: monospace;">{safe_ticket_id}</td>
          </tr>
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Event ID</td>
            <td style="padding: 6px 0; font-family: monospace;">{safe_event_id}</td>
          </tr>
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Issued At</td>
            <td style="padding: 6px 0;">{issued_at_str}</td>
          </tr>
        </table>
        <p style="margin-bottom: 0; font-size: 13px; color: #475569;">
          Present the attached PDF QR code at any on-site kiosk for instant check-in.
        </p>
      </div>
    </div>
  </body>
</html>
"""
        msg.add_alternative(html_body, subtype="html")
        msg.add_attachment(
            pdf_bytes,
            maintype="application",
            subtype="pdf",
            filename=f"xhibia-ticket-{ticket.ticket_id}.pdf",
        )
        return msg
