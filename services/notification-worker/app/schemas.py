from __future__ import annotations

import re
from datetime import datetime
from typing import Literal
from uuid import UUID

from pydantic import BaseModel, Field, field_validator

_EMAIL_PATTERN = re.compile(r"^[^@\s]+@[^@\s]+\.[^@\s]+$")


class TicketIssuedPayload(BaseModel):
    """Event schema published by ticketing-service on routing key `ticket.issued`."""

    event_type: Literal["ticket.issued"]
    ticket_id: UUID
    event_id: UUID
    ticket_type_id: UUID
    ticket_type_name: str = Field(default="General Admission", min_length=1, max_length=255)
    section: str | None = Field(default=None, max_length=100)
    perks: list[str] = Field(default_factory=list)
    badge_label: str | None = Field(default=None, max_length=50)
    pass_kind: Literal["standard", "staff", "invitee"] = Field(default="standard")
    invited_by: str | None = Field(default=None, max_length=255)
    user_id: UUID
    attendee_name: str = Field(min_length=1, max_length=255)
    attendee_email: str = Field(min_length=3, max_length=255)
    qr_token: str = Field(min_length=1, max_length=255)
    issued_at: datetime

    @property
    def display_badge_label(self) -> str:
        """Primary role/tier label printed prominently on passes and badges."""
        return self.badge_label or self.ticket_type_name

    @field_validator("ticket_type_name", mode="before")
    @classmethod
    def normalize_ticket_type_name(cls, value: object) -> str:
        if value is None:
            return "General Admission"
        if isinstance(value, str):
            stripped = value.strip()
            return stripped if stripped else "General Admission"
        return str(value)

    @field_validator("section", "badge_label", "invited_by", mode="before")
    @classmethod
    def normalize_optional_text(cls, value: object) -> str | None:
        if value is None:
            return None
        if isinstance(value, str):
            stripped = value.strip()
            return stripped if stripped else None
        return str(value)

    @field_validator("pass_kind", mode="before")
    @classmethod
    def normalize_pass_kind(cls, value: object) -> str:
        if value is None:
            return "standard"
        if isinstance(value, str):
            normalized = value.strip().lower()
            return normalized if normalized else "standard"
        return str(value)

    @field_validator("perks", mode="before")
    @classmethod
    def normalize_perks(cls, value: object) -> list[str]:
        if value is None:
            return []
        if isinstance(value, list):
            return [str(item).strip() for item in value if str(item).strip()]
        raise ValueError("perks must be a list of strings.")

    @field_validator("attendee_email")
    @classmethod
    def validate_email_format(cls, value: str) -> str:
        normalized = value.strip().lower()
        if not _EMAIL_PATTERN.fullmatch(normalized):
            raise ValueError("attendee_email must be a valid email address.")
        return normalized


class ExhibitorProvisionedPayload(BaseModel):
    """Event schema published by event-service on `exhibitor.account_provisioned`."""

    event_type: Literal["exhibitor.account_provisioned"] = "exhibitor.account_provisioned"
    event_id: UUID
    event_title: str = Field(min_length=1, max_length=255)
    company_name: str = Field(min_length=1, max_length=255)
    email: str = Field(min_length=3, max_length=255)
    booth_number: str | None = Field(default=None, max_length=50)
    staff_quota: int = Field(ge=0)
    invitee_quota: int = Field(ge=0)
    is_new_account: bool
    temporary_password: str | None = Field(default=None, max_length=128)

    @field_validator("event_title", "company_name", mode="before")
    @classmethod
    def strip_required_text(cls, value: object) -> str:
        return str(value).strip() if value is not None else ""

    @field_validator("booth_number", "temporary_password", mode="before")
    @classmethod
    def normalize_optional_str(cls, value: object) -> str | None:
        if value is None:
            return None
        stripped = str(value).strip()
        return stripped if stripped else None

    @field_validator("email")
    @classmethod
    def validate_exhibitor_email(cls, value: str) -> str:
        normalized = value.strip().lower()
        if not _EMAIL_PATTERN.fullmatch(normalized):
            raise ValueError("email must be a valid email address.")
        return normalized


class TicketCancelledPayload(BaseModel):
    """Event schema published by ticketing-service on routing key `ticket.cancelled`."""

    event_type: Literal["ticket.cancelled"] = "ticket.cancelled"
    ticket_id: UUID
    event_id: UUID
    ticket_type_id: UUID
    ticket_type_name: str = Field(default="Event Pass", min_length=1, max_length=255)
    attendee_name: str = Field(min_length=1, max_length=255)
    attendee_email: str = Field(min_length=3, max_length=255)
    refunded_amount_minor: int = Field(default=0, ge=0)
    currency: str = Field(default="TRY", min_length=3, max_length=3)
    refund_id: str | None = Field(default=None, max_length=100)
    reason: str | None = Field(default=None, max_length=255)
    cancelled_at: datetime | None = None

    @field_validator("ticket_type_name", mode="before")
    @classmethod
    def normalize_cancelled_ticket_type_name(cls, value: object) -> str:
        if value is None:
            return "Event Pass"
        stripped = str(value).strip()
        return stripped if stripped else "Event Pass"

    @field_validator("attendee_name", mode="before")
    @classmethod
    def strip_attendee_name(cls, value: object) -> str:
        return str(value).strip() if value is not None else ""

    @field_validator("currency", mode="before")
    @classmethod
    def normalize_currency(cls, value: object) -> str:
        if value is None:
            return "TRY"
        normalized = str(value).strip().upper()
        return normalized if len(normalized) == 3 else "TRY"

    @field_validator("refund_id", "reason", mode="before")
    @classmethod
    def normalize_optional_cancel_text(cls, value: object) -> str | None:
        if value is None:
            return None
        stripped = str(value).strip()
        return stripped if stripped else None

    @field_validator("attendee_email")
    @classmethod
    def validate_cancelled_email(cls, value: str) -> str:
        normalized = value.strip().lower()
        if not _EMAIL_PATTERN.fullmatch(normalized):
            raise ValueError("attendee_email must be a valid email address.")
        return normalized


class WaitlistSpotAvailablePayload(BaseModel):
    """Event schema published by ticketing-service on `waitlist.spot_available`."""

    event_type: Literal["waitlist.spot_available"] = "waitlist.spot_available"
    waitlist_entry_id: UUID
    event_id: UUID
    ticket_type_id: UUID
    ticket_type_name: str = Field(default="Event Pass", min_length=1, max_length=255)
    attendee_name: str = Field(min_length=1, max_length=150)
    attendee_email: str = Field(min_length=3, max_length=255)

    @field_validator("ticket_type_name", mode="before")
    @classmethod
    def normalize_waitlist_ticket_type_name(cls, value: object) -> str:
        if value is None:
            return "Event Pass"
        stripped = str(value).strip()
        return stripped if stripped else "Event Pass"

    @field_validator("attendee_name", mode="before")
    @classmethod
    def strip_waitlist_attendee_name(cls, value: object) -> str:
        return str(value).strip() if value is not None else ""

    @field_validator("attendee_email")
    @classmethod
    def validate_waitlist_email(cls, value: str) -> str:
        normalized = value.strip().lower()
        if not _EMAIL_PATTERN.fullmatch(normalized):
            raise ValueError("attendee_email must be a valid email address.")
        return normalized
