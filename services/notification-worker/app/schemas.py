from __future__ import annotations

import re
from datetime import datetime
from typing import Literal
from uuid import UUID

from pydantic import BaseModel, Field, field_validator

_EMAIL_PATTERN = re.compile(r"^[^@\s]+@[^@\s]+\.[^@\s]+$")


class TicketIssuedPayload(BaseModel):
    """Exact event schema published by ticketing-service on routing key `ticket.issued`."""

    event_type: Literal["ticket.issued"]
    ticket_id: UUID
    event_id: UUID
    ticket_type_id: UUID
    ticket_type_name: str = Field(min_length=1, max_length=255)
    user_id: UUID
    attendee_name: str = Field(min_length=1, max_length=255)
    attendee_email: str = Field(min_length=3, max_length=255)
    qr_token: str = Field(min_length=1, max_length=255)
    issued_at: datetime

    @field_validator("attendee_email")
    @classmethod
    def validate_email_format(cls, value: str) -> str:
        normalized = value.strip().lower()
        if not _EMAIL_PATTERN.fullmatch(normalized):
            raise ValueError("attendee_email must be a valid email address.")
        return normalized
