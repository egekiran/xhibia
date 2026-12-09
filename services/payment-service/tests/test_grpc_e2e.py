from __future__ import annotations

from uuid import uuid4

import grpc
import pytest

from app.grpc.generated import payment_pb2, payment_pb2_grpc


async def test_grpc_create_confirm_and_get_status_end_to_end(
    grpc_stub: payment_pb2_grpc.PaymentServiceStub,
) -> None:
    idempotency_key = f"grpc-idem-{uuid4()}"
    event_id = str(uuid4())
    order_id = str(uuid4())
    user_id = str(uuid4())

    create_req = payment_pb2.CreatePaymentIntentRequest(
        idempotency_key=idempotency_key,
        event_id=event_id,
        order_id=order_id,
        user_id=user_id,
        amount_minor=29900,
        currency="TRY",
    )

    first = await grpc_stub.CreatePaymentIntent(create_req)
    assert first.payment_id
    assert first.order_id == order_id
    assert first.event_id == event_id
    assert first.amount_minor == 29900
    assert first.currency == "TRY"
    assert first.status == payment_pb2.PENDING
    assert first.failure_reason == ""
    assert first.created_at != ""

    # Idempotent replay returns exact same payment.
    second = await grpc_stub.CreatePaymentIntent(create_req)
    assert second.payment_id == first.payment_id

    # GetPaymentStatus returns PENDING.
    status_before = await grpc_stub.GetPaymentStatus(
        payment_pb2.GetPaymentStatusRequest(payment_id=first.payment_id)
    )
    assert status_before.status == payment_pb2.PENDING

    # ConfirmPayment with 4242 transitions PENDING -> PAID.
    confirmed = await grpc_stub.ConfirmPayment(
        payment_pb2.ConfirmPaymentRequest(payment_id=first.payment_id, card_last4="4242")
    )
    assert confirmed.status == payment_pb2.PAID
    assert confirmed.failure_reason == ""

    # GetPaymentStatus reflects PAID.
    status_after = await grpc_stub.GetPaymentStatus(
        payment_pb2.GetPaymentStatusRequest(payment_id=first.payment_id)
    )
    assert status_after.status == payment_pb2.PAID

    # Re-confirming PAID payment fails with FAILED_PRECONDITION.
    with pytest.raises(grpc.aio.AioRpcError) as exc_info:
        await grpc_stub.ConfirmPayment(
            payment_pb2.ConfirmPaymentRequest(payment_id=first.payment_id, card_last4="4242")
        )
    assert exc_info.value.code() == grpc.StatusCode.FAILED_PRECONDITION


async def test_grpc_confirm_0000_fails_and_error_codes_are_mapped(
    grpc_stub: payment_pb2_grpc.PaymentServiceStub,
) -> None:
    created = await grpc_stub.CreatePaymentIntent(
        payment_pb2.CreatePaymentIntentRequest(
            idempotency_key=f"grpc-fail-{uuid4()}",
            event_id=str(uuid4()),
            order_id=str(uuid4()),
            user_id=str(uuid4()),
            amount_minor=5000,
            currency="USD",
        )
    )

    declined = await grpc_stub.ConfirmPayment(
        payment_pb2.ConfirmPaymentRequest(payment_id=created.payment_id, card_last4="0000")
    )
    assert declined.status == payment_pb2.FAILED
    assert declined.failure_reason != ""

    # Missing payment returns NOT_FOUND.
    with pytest.raises(grpc.aio.AioRpcError) as not_found_exc:
        await grpc_stub.GetPaymentStatus(
            payment_pb2.GetPaymentStatusRequest(payment_id=str(uuid4()))
        )
    assert not_found_exc.value.code() == grpc.StatusCode.NOT_FOUND

    # Invalid UUID returns INVALID_ARGUMENT.
    with pytest.raises(grpc.aio.AioRpcError) as invalid_exc:
        await grpc_stub.GetPaymentStatus(
            payment_pb2.GetPaymentStatusRequest(payment_id="not-a-uuid")
        )
    assert invalid_exc.value.code() == grpc.StatusCode.INVALID_ARGUMENT
