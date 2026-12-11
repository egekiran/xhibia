from __future__ import annotations

import re
from datetime import UTC, datetime
from uuid import UUID, uuid4

from sqlalchemy.exc import IntegrityError
from sqlalchemy.ext.asyncio import AsyncSession

from app.core.exceptions import (
    InvalidPaymentInputError,
    InvalidPaymentStateError,
    PaymentForbiddenError,
    PaymentNotFoundError,
)
from app.core.security import AuthContext
from app.models.payment import Payment, PaymentStatus
from app.repositories.payment_repository import PaymentRepository
from app.schemas.payment import CreatePaymentIntentInput

CARD_LAST4_PATTERN = re.compile(r"^\d{4}$")
SIMULATED_DECLINE_LAST4 = "0000"


class PaymentService:
    def __init__(self, session: AsyncSession) -> None:
        self._session = session
        self._repository = PaymentRepository(session)

    async def create_payment_intent(self, payload: CreatePaymentIntentInput) -> Payment:
        async with self._session.begin():
            existing = await self._repository.get_by_idempotency_key(payload.idempotency_key)
            if existing is not None:
                return existing

            payment = Payment(
                idempotency_key=payload.idempotency_key,
                event_id=payload.event_id,
                order_id=payload.order_id,
                user_id=payload.user_id,
                amount_minor=payload.amount_minor,
                currency=payload.currency,
                status=PaymentStatus.PENDING,
            )

            try:
                async with self._session.begin_nested():
                    return await self._repository.add(payment)
            except IntegrityError:
                existing = await self._repository.get_by_idempotency_key(payload.idempotency_key)
                if existing is not None:
                    return existing
                raise

    async def confirm_payment(
        self,
        payment_id: UUID,
        card_last4: str,
        *,
        auth: AuthContext | None = None,
    ) -> Payment:
        if not CARD_LAST4_PATTERN.fullmatch(card_last4):
            raise InvalidPaymentInputError("card_last4 must be exactly 4 numeric digits.")

        async with self._session.begin():
            payment = await self._repository.get_by_id(payment_id, for_update=True)
            if payment is None:
                raise PaymentNotFoundError(f"Payment [{payment_id}] not found.")

            if auth is not None:
                self.assert_can_access_payment(payment, auth)

            if payment.status != PaymentStatus.PENDING:
                raise InvalidPaymentStateError(
                    f"Cannot confirm payment in '{payment.status.value}' status."
                )

            payment.card_last4 = card_last4
            if card_last4 == SIMULATED_DECLINE_LAST4:
                payment.status = PaymentStatus.FAILED
                payment.failure_reason = "Card declined (simulated failure)."
            else:
                payment.status = PaymentStatus.PAID
                payment.failure_reason = None

            return await self._repository.save(payment)

    async def get_payment(
        self,
        payment_id: UUID,
        *,
        auth: AuthContext | None = None,
    ) -> Payment:
        payment = await self._repository.get_by_id(payment_id)
        if payment is None:
            raise PaymentNotFoundError(f"Payment [{payment_id}] not found.")

        if auth is not None:
            self.assert_can_access_payment(payment, auth)

        return payment

    async def refund_payment(
        self,
        transaction_id: UUID,
        idempotency_key: str,
        reason: str | None = None,
    ) -> Payment:
        normalized_key = idempotency_key.strip()
        if not normalized_key or len(normalized_key) > 255:
            raise InvalidPaymentInputError(
                "idempotency_key must be non-empty and at most 255 characters."
            )

        normalized_reason: str | None = None
        if reason is not None:
            stripped_reason = reason.strip()
            if len(stripped_reason) > 255:
                raise InvalidPaymentInputError("reason must be at most 255 characters.")
            normalized_reason = stripped_reason or None

        async with self._session.begin():
            existing_by_key = await self._repository.get_by_refund_idempotency_key(normalized_key)
            if existing_by_key is not None:
                if existing_by_key.id != transaction_id:
                    raise InvalidPaymentInputError(
                        "idempotency_key already used for a different transaction."
                    )
                return existing_by_key

            payment = await self._repository.get_by_id(transaction_id, for_update=True)
            if payment is None:
                raise PaymentNotFoundError(f"Payment [{transaction_id}] not found.")

            if payment.status == PaymentStatus.REFUNDED:
                return payment

            if payment.status != PaymentStatus.PAID:
                raise InvalidPaymentStateError(
                    f"Cannot refund payment in '{payment.status.value}' status."
                )

            payment.status = PaymentStatus.REFUNDED
            payment.refund_id = f"re_{uuid4().hex[:24]}"
            payment.refund_idempotency_key = normalized_key
            payment.refund_reason = normalized_reason
            payment.refunded_at = datetime.now(UTC)

            try:
                async with self._session.begin_nested():
                    return await self._repository.save(payment)
            except IntegrityError:
                existing = await self._repository.get_by_refund_idempotency_key(normalized_key)
                if existing is not None and existing.id == transaction_id:
                    return existing
                raise

    @staticmethod
    def assert_can_access_payment(payment: Payment, auth: AuthContext) -> None:
        if auth.role == "super_admin":
            return

        if auth.role == "organizer":
            if auth.event_id is None or auth.event_id == payment.event_id:
                return

        if payment.user_id == auth.user_id:
            if auth.event_id is None or auth.event_id == payment.event_id:
                return

        raise PaymentForbiddenError("Forbidden: you do not have permission to access this payment.")
