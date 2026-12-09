from __future__ import annotations

from collections.abc import AsyncIterator
from uuid import UUID

from fastapi import APIRouter, Depends, Request
from sqlalchemy.ext.asyncio import AsyncSession

from app.core.security import AuthContext, get_current_auth
from app.schemas.payment import ConfirmPaymentRequest, PaymentResponseSchema
from app.services.payment_service import PaymentService

router = APIRouter(prefix="/api/v1/payments", tags=["payments"])


async def get_session(request: Request) -> AsyncIterator[AsyncSession]:
    async with request.app.state.session_factory() as session:
        yield session


@router.get("/{payment_id}", response_model=PaymentResponseSchema)
async def get_payment(
    payment_id: UUID,
    auth: AuthContext = Depends(get_current_auth),
    session: AsyncSession = Depends(get_session),
) -> PaymentResponseSchema:
    service = PaymentService(session)
    payment = await service.get_payment(payment_id, auth=auth)
    return PaymentResponseSchema.model_validate(payment)


@router.post("/{payment_id}/confirm", response_model=PaymentResponseSchema)
async def confirm_payment(
    payment_id: UUID,
    payload: ConfirmPaymentRequest,
    auth: AuthContext = Depends(get_current_auth),
    session: AsyncSession = Depends(get_session),
) -> PaymentResponseSchema:
    service = PaymentService(session)
    payment = await service.confirm_payment(payment_id, payload.card_last4, auth=auth)
    return PaymentResponseSchema.model_validate(payment)
