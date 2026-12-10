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
