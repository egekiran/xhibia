from __future__ import annotations

import html
from datetime import UTC
from email.message import EmailMessage
from email.utils import formataddr

import aiosmtplib

from app.config import Settings
from app.schemas import (
    ExhibitorProvisionedPayload,
    TicketCancelledPayload,
    TicketIssuedPayload,
    WaitlistSpotAvailablePayload,
)


class TicketMailer:
    """Delivers HTML + plain-text ticket emails with attached PDF passes via async SMTP."""

    def __init__(self, settings: Settings) -> None:
        self._settings = settings

    async def send_ticket_email(self, ticket: TicketIssuedPayload, pdf_bytes: bytes) -> None:
        message = self._build_message(ticket, pdf_bytes)
        await self._send_email(message)

    async def send_exhibitor_onboarding_email(
        self, payload: ExhibitorProvisionedPayload
    ) -> None:
        message = self._build_exhibitor_onboarding_message(payload)
        await self._send_email(message)

    async def send_ticket_cancelled_email(self, payload: TicketCancelledPayload) -> None:
        message = self._build_ticket_cancelled_message(payload)
        await self._send_email(message)

    async def send_waitlist_spot_available_email(
        self, payload: WaitlistSpotAvailablePayload
    ) -> None:
        message = self._build_waitlist_spot_available_message(payload)
        await self._send_email(message)

    async def _send_email(self, message: EmailMessage) -> None:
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

        issued_at_str = ticket.issued_at.astimezone(UTC).strftime("%Y-%m-%d %H:%M UTC")
        host_name = ticket.invited_by or "an Exhibitor"

        if ticket.pass_kind == "invitee":
            msg["Subject"] = (
                f"Official Invitation from {ticket.invited_by} — Xhibia"
                if ticket.invited_by
                else "Official Invitation — Xhibia"
            )
            header_subtitle = "OFFICIAL INVITATION"
            intro_plain = (
                f"You are invited by {host_name}. "
                "Your official guest QR invitation is attached as a PDF."
            )
            intro_html = (
                f"You are invited by <strong>{html.escape(host_name)}</strong>. "
                "Your official guest QR invitation is attached as a PDF."
            )
            host_label = "Invited By"
            attachment_name = f"xhibia-invitation-{ticket.ticket_id}.pdf"
        elif ticket.pass_kind == "staff":
            msg["Subject"] = (
                f"Exhibitor Staff Pass — {ticket.invited_by}"
                if ticket.invited_by
                else f"Exhibitor Staff Pass — {ticket.ticket_type_name}"
            )
            header_subtitle = "EXHIBITOR STAFF PASS"
            intro_plain = (
                f"Your exhibitor staff pass for {host_name} has been issued "
                "and your scannable QR pass is attached as a PDF."
            )
            intro_html = (
                f"Your exhibitor staff pass for <strong>{html.escape(host_name)}</strong> "
                "has been issued and your scannable QR pass is attached as a PDF."
            )
            host_label = "Exhibitor"
            attachment_name = f"xhibia-staff-pass-{ticket.ticket_id}.pdf"
        else:
            msg["Subject"] = f"Your Xhibia Ticket — {ticket.ticket_type_name}"
            header_subtitle = "ADMISSION PASS CONFIRMATION"
            intro_plain = f"Your ticket ({ticket.ticket_type_name}) has been issued."
            intro_html = (
                "Your ticket has been issued and your scannable QR pass is attached as a PDF."
            )
            host_label = None
            attachment_name = f"xhibia-ticket-{ticket.ticket_id}.pdf"

        host_plain = (
            f"{host_label}: {ticket.invited_by}\n" if host_label and ticket.invited_by else ""
        )
        section_plain = f"Section: {ticket.section}\n" if ticket.section else ""
        badge_plain = f"Badge: {ticket.display_badge_label}\n"
        perks_plain = (
            f"Perks: {', '.join(ticket.perks)}\n" if ticket.perks else ""
        )

        plain_body = (
            f"Hello {ticket.attendee_name},\n\n"
            f"{intro_plain}\n"
            f"{host_plain}"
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
        host_row = (
            f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">{html.escape(host_label)}</td>
            <td style="padding: 6px 0; font-weight: 600;">{html.escape(ticket.invited_by)}</td>
          </tr>"""
            if host_label and ticket.invited_by
            else ""
        )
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
          {header_subtitle}
        </p>
      </div>
      <div style="padding: 24px;">
        <p style="margin-top: 0;">Hello <strong>{safe_name}</strong>,</p>
        <p>{intro_html}</p>
        <table style="width: 100%; border-collapse: collapse; margin: 16px 0; font-size: 14px;">
          {host_row}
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
            filename=attachment_name,
        )
        return msg

    def _build_exhibitor_onboarding_message(
        self, payload: ExhibitorProvisionedPayload
    ) -> EmailMessage:
        msg = EmailMessage()
        msg["From"] = formataddr((self._settings.smtp_from_name, self._settings.smtp_from_email))
        msg["To"] = payload.email
        msg["Subject"] = f"Welcome to {payload.event_title} — Exhibition Portal Access"

        booth_plain = f"Booth Number: {payload.booth_number}\n" if payload.booth_number else ""
        if payload.is_new_account and payload.temporary_password:
            credentials_plain = (
                "Your Exhibition Portal exhibitor account has been created:\n"
                f"Login Email: {payload.email}\n"
                f"Temporary Password: {payload.temporary_password}\n"
                "Please sign in to the Exhibition Portal and update your password.\n\n"
            )
            credentials_html = f"""
        <div style="margin: 16px 0; padding: 14px 16px; background: #f8fafc;
                    border: 1px solid #cbd5e1; border-radius: 6px; font-size: 14px;">
          <p style="margin: 0 0 8px; font-weight: 600; color: #0f172a;">
            Your Exhibition Portal Credentials
          </p>
          <p style="margin: 4px 0;"><strong>Login Email:</strong> {html.escape(payload.email)}</p>
          <p style="margin: 4px 0;">
            <strong>Temporary Password:</strong>
            <code style="background: #e2e8f0; padding: 2px 6px; border-radius: 4px;">
              {html.escape(payload.temporary_password)}
            </code>
          </p>
          <p style="margin: 8px 0 0; font-size: 12px; color: #475569;">
            Sign in to the Exhibition Portal to manage your catalog, staff passes, and invitations.
          </p>
        </div>"""
        else:
            credentials_plain = (
                f"You can sign in to the Exhibition Portal using your existing account "
                f"({payload.email}).\n\n"
            )
            credentials_html = f"""
        <p style="font-size: 14px; color: #334155;">
          You can sign in to the <strong>Exhibition Portal</strong> using your existing account
          (<strong>{html.escape(payload.email)}</strong>) to manage your booth catalog,
          staff passes, and guest invitations.
        </p>"""

        plain_body = (
            f"Welcome {payload.company_name},\n\n"
            f"You have been registered as an exhibitor for {payload.event_title} "
            "on the Exhibition Portal.\n\n"
            f"{booth_plain}"
            f"Staff Pass Quota: {payload.staff_quota}\n"
            f"Guest Invitee Quota: {payload.invitee_quota}\n\n"
            f"{credentials_plain}"
            "— Xhibia Exhibition Portal\n"
        )
        msg.set_content(plain_body)

        safe_company = html.escape(payload.company_name)
        safe_event = html.escape(payload.event_title)
        booth_row = (
            f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Booth Number</td>
            <td style="padding: 6px 0; font-weight: 600;">{html.escape(payload.booth_number)}</td>
          </tr>"""
            if payload.booth_number
            else ""
        )

        html_body = f"""<!DOCTYPE html>
<html lang="en">
  <body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
               color: #0f172a; margin: 0; padding: 24px; background-color: #f8fafc;">
    <div style="max-width: 560px; margin: 0 auto; background: #ffffff;
                border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
      <div style="background: #0f172a; color: #ffffff; padding: 20px 24px;">
        <h1 style="margin: 0; font-size: 18px; letter-spacing: 0.08em;">EXHIBITION PORTAL</h1>
        <p style="margin: 4px 0 0; font-size: 12px; color: #94a3b8;">
          EXHIBITOR ONBOARDING
        </p>
      </div>
      <div style="padding: 24px;">
        <p style="margin-top: 0;">Welcome <strong>{safe_company}</strong>,</p>
        <p>
          Your company has been registered as an exhibitor for
          <strong>{safe_event}</strong> on the Exhibition Portal.
        </p>
        <table style="width: 100%; border-collapse: collapse; margin: 16px 0; font-size: 14px;">
          {booth_row}
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Staff Pass Quota</td>
            <td style="padding: 6px 0; font-weight: 600;">{payload.staff_quota}</td>
          </tr>
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Guest Invitee Quota</td>
            <td style="padding: 6px 0; font-weight: 600;">{payload.invitee_quota}</td>
          </tr>
        </table>
        {credentials_html}
      </div>
    </div>
  </body>
</html>
"""
        msg.add_alternative(html_body, subtype="html")
        return msg

    def _build_ticket_cancelled_message(self, payload: TicketCancelledPayload) -> EmailMessage:
        msg = EmailMessage()
        msg["From"] = formataddr((self._settings.smtp_from_name, self._settings.smtp_from_email))
        msg["To"] = payload.attendee_email

        has_refund = payload.refunded_amount_minor > 0
        formatted_refund = f"{payload.refunded_amount_minor / 100:.2f} {payload.currency}"

        if has_refund:
            msg["Subject"] = f"Ticket Cancelled & Refund Processed — {payload.ticket_type_name}"
            subtitle = "Ticket cancellation and refund confirmation"
            intro_plain = (
                f"Your ticket ({payload.ticket_type_name}) has been cancelled and a refund of "
                f"{formatted_refund} has been processed."
            )
            intro_html = (
                f"Your ticket (<strong>{html.escape(payload.ticket_type_name)}</strong>) has been "
                f"cancelled and a refund of <strong>{html.escape(formatted_refund)}</strong> "
                "has been processed."
            )
        else:
            msg["Subject"] = f"Ticket Cancelled — {payload.ticket_type_name}"
            subtitle = "Ticket cancellation confirmation"
            intro_plain = f"Your ticket ({payload.ticket_type_name}) has been cancelled."
            intro_html = (
                f"Your ticket (<strong>{html.escape(payload.ticket_type_name)}</strong>) "
                "has been cancelled."
            )

        refund_plain = ""
        if has_refund:
            refund_plain = f"Refund Amount: {formatted_refund}\n"
            if payload.refund_id:
                refund_plain += f"Refund ID: {payload.refund_id}\n"

        reason_plain = f"Reason: {payload.reason}\n" if payload.reason else ""
        cancelled_at_plain = (
            f"Cancelled At: {payload.cancelled_at.astimezone(UTC).strftime('%Y-%m-%d %H:%M UTC')}\n"
            if payload.cancelled_at is not None
            else ""
        )

        plain_body = (
            f"Hello {payload.attendee_name},\n\n"
            f"{intro_plain}\n\n"
            f"Ticket Type: {payload.ticket_type_name}\n"
            f"Ticket ID: {payload.ticket_id}\n"
            f"{refund_plain}"
            f"{reason_plain}"
            f"{cancelled_at_plain}\n"
            "Your previous QR code is no longer valid for event entry.\n\n"
            "— Xhibia Platform\n"
        )
        msg.set_content(plain_body)

        safe_name = html.escape(payload.attendee_name)
        safe_type = html.escape(payload.ticket_type_name)
        safe_ticket_id = html.escape(str(payload.ticket_id))

        refund_rows = ""
        if has_refund:
            refund_rows += f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Refund Amount</td>
            <td style="padding: 6px 0; font-weight: 600; color: #047857;">
              {html.escape(formatted_refund)}
            </td>
          </tr>"""
            if payload.refund_id:
                refund_rows += f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Refund ID</td>
            <td style="padding: 6px 0; font-family: monospace;">
              {html.escape(payload.refund_id)}
            </td>
          </tr>"""

        reason_row = (
            f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Reason</td>
            <td style="padding: 6px 0;">{html.escape(payload.reason)}</td>
          </tr>"""
            if payload.reason
            else ""
        )
        cancelled_at_row = (
            f"""
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Cancelled At</td>
            <td style="padding: 6px 0;">
              {payload.cancelled_at.astimezone(UTC).strftime('%Y-%m-%d %H:%M UTC')}
            </td>
          </tr>"""
            if payload.cancelled_at is not None
            else ""
        )

        html_body = f"""<!DOCTYPE html>
<html lang="en">
  <body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
               color: #0f172a; margin: 0; padding: 24px; background-color: #f8fafc;">
    <div style="max-width: 560px; margin: 0 auto; background: #ffffff;
                border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
      <div style="background: #0f172a; color: #ffffff; padding: 20px 24px;">
        <h1 style="margin: 0; font-size: 18px;">Xhibia</h1>
        <p style="margin: 4px 0 0; font-size: 13px; color: #cbd5e1;">
          {subtitle}
        </p>
      </div>
      <div style="padding: 24px;">
        <p style="margin-top: 0;">Hello <strong>{safe_name}</strong>,</p>
        <p>{intro_html}</p>
        <table style="width: 100%; border-collapse: collapse; margin: 16px 0; font-size: 14px;">
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Ticket Type</td>
            <td style="padding: 6px 0; font-weight: 600;">{safe_type}</td>
          </tr>
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Ticket ID</td>
            <td style="padding: 6px 0; font-family: monospace;">{safe_ticket_id}</td>
          </tr>{refund_rows}{reason_row}{cancelled_at_row}
        </table>
        <p style="margin-bottom: 0; font-size: 13px; color: #475569;">
          Your previous QR code is no longer valid for event entry.
        </p>
      </div>
    </div>
  </body>
</html>
"""
        msg.add_alternative(html_body, subtype="html")
        return msg

    def _build_waitlist_spot_available_message(
        self, payload: WaitlistSpotAvailablePayload
    ) -> EmailMessage:
        msg = EmailMessage()
        msg["From"] = formataddr((self._settings.smtp_from_name, self._settings.smtp_from_email))
        msg["To"] = payload.attendee_email
        msg["Subject"] = f"A Spot Opened Up — {payload.ticket_type_name}"

        plain_body = (
            f"Hello {payload.attendee_name},\n\n"
            f"Good news! A spot just opened up for {payload.ticket_type_name}.\n\n"
            "Because availability is limited and spots are offered on a first-come basis, "
            "please sign in to Xhibia and complete your ticket registration promptly.\n\n"
            f"Ticket Tier: {payload.ticket_type_name}\n"
            f"Waitlist Reference: {payload.waitlist_entry_id}\n\n"
            "— Xhibia Platform\n"
        )
        msg.set_content(plain_body)

        safe_name = html.escape(payload.attendee_name)
        safe_tier = html.escape(payload.ticket_type_name)
        safe_ref = html.escape(str(payload.waitlist_entry_id))

        html_body = f"""<!DOCTYPE html>
<html lang="en">
  <body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
               color: #0f172a; margin: 0; padding: 24px; background-color: #f8fafc;">
    <div style="max-width: 560px; margin: 0 auto; background: #ffffff;
                border: 1px solid #e2e8f0; border-radius: 8px; overflow: hidden;">
      <div style="background: #0f172a; color: #ffffff; padding: 20px 24px;">
        <h1 style="margin: 0; font-size: 18px;">Xhibia</h1>
        <p style="margin: 4px 0 0; font-size: 13px; color: #cbd5e1;">
          Waitlist spot available
        </p>
      </div>
      <div style="padding: 24px;">
        <p style="margin-top: 0;">Hello <strong>{safe_name}</strong>,</p>
        <p>
          Good news! A spot just opened up for <strong>{safe_tier}</strong>.
        </p>
        <p style="font-size: 14px; color: #334155;">
          Availability is limited, so please sign in to Xhibia and complete your
          registration promptly to secure your pass.
        </p>
        <table style="width: 100%; border-collapse: collapse; margin: 16px 0; font-size: 14px;">
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Ticket Tier</td>
            <td style="padding: 6px 0; font-weight: 600;">{safe_tier}</td>
          </tr>
          <tr>
            <td style="padding: 6px 0; color: #64748b;">Waitlist Reference</td>
            <td style="padding: 6px 0; font-family: monospace;">{safe_ref}</td>
          </tr>
        </table>
      </div>
    </div>
  </body>
</html>
"""
        msg.add_alternative(html_body, subtype="html")
        return msg
