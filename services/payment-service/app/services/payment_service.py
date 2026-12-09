from __future__ import annotations

import re
from uuid import UUID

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
