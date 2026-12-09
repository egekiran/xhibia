from __future__ import annotations

from uuid import uuid4

import pytest
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.core.exceptions import InvalidPaymentStateError
from app.models.payment import Payment, PaymentStatus
from app.schemas.payment import CreatePaymentIntentInput
from app.services.payment_service import PaymentService


async def test_create_payment_intent_is_idempotent(
    session_factory: async_sessionmaker[AsyncSession],
) -> None:
    payload = CreatePaymentIntentInput(
        idempotency_key=f"idem-{uuid4()}",
        event_id=uuid4(),
        order_id=uuid4(),
        user_id=uuid4(),
        amount_minor=15000,
        currency="try",
    )

    async with session_factory() as session1:
        first = await PaymentService(session1).create_payment_intent(payload)

    async with session_factory() as session2:
        second = await PaymentService(session2).create_payment_intent(payload)

    assert first.id == second.id
    assert first.status == PaymentStatus.PENDING
    assert first.currency == "TRY"
    assert first.amount_minor == 15000

    async with session_factory() as session3:
        count = await session3.scalar(select(func.count()).select_from(Payment))
        assert count == 1


async def test_confirm_payment_succeeds_for_4242_and_blocks_reconfirmation(
    session_factory: async_sessionmaker[AsyncSession],
) -> None:
    payload = CreatePaymentIntentInput(
        idempotency_key=f"idem-{uuid4()}",
        event_id=uuid4(),
        order_id=uuid4(),
        user_id=uuid4(),
        amount_minor=49900,
        currency="USD",
    )

    async with session_factory() as session:
        created = await PaymentService(session).create_payment_intent(payload)

    async with session_factory() as session:
        paid = await PaymentService(session).confirm_payment(created.id, "4242")

    assert paid.status == PaymentStatus.PAID
    assert paid.card_last4 == "4242"
    assert paid.failure_reason is None

    with pytest.raises(InvalidPaymentStateError):
        async with session_factory() as session:
            await PaymentService(session).confirm_payment(created.id, "4242")


async def test_confirm_payment_fails_for_0000_and_blocks_retry_on_failed_payment(
    session_factory: async_sessionmaker[AsyncSession],
) -> None:
    payload = CreatePaymentIntentInput(
        idempotency_key=f"idem-{uuid4()}",
        event_id=uuid4(),
        order_id=uuid4(),
        user_id=uuid4(),
        amount_minor=2500,
        currency="EUR",
    )

    async with session_factory() as session:
        created = await PaymentService(session).create_payment_intent(payload)

    async with session_factory() as session:
        failed = await PaymentService(session).confirm_payment(created.id, "0000")

    assert failed.status == PaymentStatus.FAILED
    assert failed.card_last4 == "0000"
    assert failed.failure_reason is not None and "declined" in failed.failure_reason.lower()

    with pytest.raises(InvalidPaymentStateError):
        async with session_factory() as session:
            await PaymentService(session).confirm_payment(created.id, "4242")
