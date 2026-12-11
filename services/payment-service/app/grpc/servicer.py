from __future__ import annotations

from datetime import UTC
from uuid import UUID

import grpc
from pydantic import ValidationError
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.core.exceptions import (
    InvalidPaymentInputError,
    InvalidPaymentStateError,
    PaymentNotFoundError,
)
from app.grpc.generated import payment_pb2, payment_pb2_grpc
from app.models.payment import Payment, PaymentStatus
from app.schemas.payment import CreatePaymentIntentInput
from app.services.payment_service import PaymentService

_PROTO_STATUS_MAP: dict[PaymentStatus, int] = {
    PaymentStatus.PENDING: payment_pb2.PENDING,
    PaymentStatus.PAID: payment_pb2.PAID,
    PaymentStatus.FAILED: payment_pb2.FAILED,
    PaymentStatus.REFUNDED: payment_pb2.REFUNDED,
}


def _to_proto_response(payment: Payment) -> payment_pb2.PaymentResponse:
    created_at_iso = payment.created_at.astimezone(UTC).isoformat()
    return payment_pb2.PaymentResponse(
        payment_id=str(payment.id),
        order_id=str(payment.order_id),
        event_id=str(payment.event_id),
        amount_minor=payment.amount_minor,
        currency=payment.currency,
        status=_PROTO_STATUS_MAP.get(payment.status, payment_pb2.PAYMENT_STATUS_UNSPECIFIED),
        failure_reason=payment.failure_reason or "",
        created_at=created_at_iso,
    )


def _parse_uuid(raw: str, field_name: str) -> UUID:
    try:
        return UUID(raw)
    except ValueError as exc:
        raise InvalidPaymentInputError(f"{field_name} must be a valid UUID.") from exc


class PaymentGrpcServicer(payment_pb2_grpc.PaymentServiceServicer):
    def __init__(self, session_factory: async_sessionmaker[AsyncSession]) -> None:
        self._session_factory = session_factory

    async def CreatePaymentIntent(
        self,
        request: payment_pb2.CreatePaymentIntentRequest,
        context: grpc.aio.ServicerContext,
    ) -> payment_pb2.PaymentResponse:
        try:
            payload = CreatePaymentIntentInput(
                idempotency_key=request.idempotency_key,
                event_id=_parse_uuid(request.event_id, "event_id"),
                order_id=_parse_uuid(request.order_id, "order_id"),
                user_id=_parse_uuid(request.user_id, "user_id"),
                amount_minor=request.amount_minor,
                currency=request.currency,
            )
        except (ValidationError, InvalidPaymentInputError) as exc:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))

        async with self._session_factory() as session:
            service = PaymentService(session)
            payment = await service.create_payment_intent(payload)
            return _to_proto_response(payment)

    async def ConfirmPayment(
        self,
        request: payment_pb2.ConfirmPaymentRequest,
        context: grpc.aio.ServicerContext,
    ) -> payment_pb2.PaymentResponse:
        try:
            payment_id = _parse_uuid(request.payment_id, "payment_id")
            async with self._session_factory() as session:
                service = PaymentService(session)
                payment = await service.confirm_payment(payment_id, request.card_last4)
                return _to_proto_response(payment)
        except InvalidPaymentInputError as exc:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))
        except PaymentNotFoundError as exc:
            await context.abort(grpc.StatusCode.NOT_FOUND, str(exc))
        except InvalidPaymentStateError as exc:
            await context.abort(grpc.StatusCode.FAILED_PRECONDITION, str(exc))

    async def GetPaymentStatus(
        self,
        request: payment_pb2.GetPaymentStatusRequest,
        context: grpc.aio.ServicerContext,
    ) -> payment_pb2.PaymentResponse:
        try:
            payment_id = _parse_uuid(request.payment_id, "payment_id")
            async with self._session_factory() as session:
                service = PaymentService(session)
                payment = await service.get_payment(payment_id)
                return _to_proto_response(payment)
        except InvalidPaymentInputError as exc:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))
        except PaymentNotFoundError as exc:
            await context.abort(grpc.StatusCode.NOT_FOUND, str(exc))

    async def RefundPayment(
        self,
        request: payment_pb2.RefundPaymentRequest,
        context: grpc.aio.ServicerContext,
    ) -> payment_pb2.RefundPaymentResponse:
        try:
            transaction_id = _parse_uuid(request.transaction_id, "transaction_id")
            async with self._session_factory() as session:
                service = PaymentService(session)
                payment = await service.refund_payment(
                    transaction_id=transaction_id,
                    idempotency_key=request.idempotency_key,
                    reason=request.reason or None,
                )
                return payment_pb2.RefundPaymentResponse(
                    refund_id=payment.refund_id or "",
                    status=payment.status.value,
                    refunded_amount_minor=payment.amount_minor,
                    currency=payment.currency,
                )
        except InvalidPaymentInputError as exc:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))
        except PaymentNotFoundError as exc:
            await context.abort(grpc.StatusCode.NOT_FOUND, str(exc))
        except InvalidPaymentStateError as exc:
            await context.abort(grpc.StatusCode.FAILED_PRECONDITION, str(exc))
