from __future__ import annotations

from datetime import datetime
from uuid import UUID

from pydantic import BaseModel, ConfigDict, Field, field_validator

from app.models.payment import PaymentStatus


class CreatePaymentIntentInput(BaseModel):
    idempotency_key: str = Field(min_length=1, max_length=255)
    event_id: UUID
    order_id: UUID
    user_id: UUID
    amount_minor: int = Field(gt=0)
    currency: str = Field(min_length=3, max_length=3)

    @field_validator("idempotency_key")
    @classmethod
    def strip_idempotency_key(cls, value: str) -> str:
        stripped = value.strip()
        if not stripped:
            raise ValueError("idempotency_key must not be blank.")
        return stripped

    @field_validator("currency")
    @classmethod
    def normalize_currency(cls, value: str) -> str:
        normalized = value.strip().upper()
        if len(normalized) != 3 or not normalized.isalpha():
            raise ValueError("currency must be a 3-letter ISO 4217 code.")
        return normalized


class ConfirmPaymentRequest(BaseModel):
    card_last4: str = Field(pattern=r"^\d{4}$")


class PaymentResponseSchema(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: UUID
    idempotency_key: str
    event_id: UUID
    order_id: UUID
    user_id: UUID
    amount_minor: int
    currency: str
    status: PaymentStatus
    card_last4: str | None
    failure_reason: str | None
    refund_id: str | None = None
    refund_reason: str | None = None
    refunded_at: datetime | None = None
    created_at: datetime
    updated_at: datetime


class HealthResponseSchema(BaseModel):
    status: str
    service: str
    database: str
