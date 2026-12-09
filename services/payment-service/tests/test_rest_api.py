from __future__ import annotations

from collections.abc import Callable
from uuid import uuid4

import httpx
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.schemas.payment import CreatePaymentIntentInput
from app.services.payment_service import PaymentService
from tests.conftest import _generate_rsa_keypair


async def test_health_endpoint_returns_ok(http_client: httpx.AsyncClient) -> None:
    response = await http_client.get("/health")
    assert response.status_code == 200
    assert response.json() == {
        "status": "ok",
        "service": "payment-service",
        "database": "connected",
    }


async def test_rest_get_and_confirm_payment_with_jwt_and_rbac(
    http_client: httpx.AsyncClient,
    session_factory: async_sessionmaker[AsyncSession],
    issue_jwt: Callable[..., str],
) -> None:
    owner_id = uuid4()
    other_user_id = uuid4()
    event_id = uuid4()
    other_event_id = uuid4()

    async with session_factory() as session:
        payment = await PaymentService(session).create_payment_intent(
            CreatePaymentIntentInput(
                idempotency_key=f"rest-{uuid4()}",
                event_id=event_id,
                order_id=uuid4(),
                user_id=owner_id,
                amount_minor=7500,
                currency="TRY",
            )
        )

    # Unauthenticated request rejected.
    assert (await http_client.get(f"/api/v1/payments/{payment.id}")).status_code == 401

    # Forged and expired tokens rejected.
    forged_private, _ = _generate_rsa_keypair()
    forged = issue_jwt(role="super_admin", private_key_override=forged_private)
    expired = issue_jwt(role="super_admin", ttl_seconds=-30)
    assert (
        await http_client.get(
            f"/api/v1/payments/{payment.id}",
            headers={"Authorization": f"Bearer {forged}"},
        )
    ).status_code == 401
    assert (
        await http_client.get(
            f"/api/v1/payments/{payment.id}",
            headers={"Authorization": f"Bearer {expired}"},
        )
    ).status_code == 401

    # Unrelated visitor & organizer scoped to a different event are forbidden.
    other_visitor = issue_jwt(role="visitor", user_id=other_user_id)
    wrong_organizer = issue_jwt(role="organizer", user_id=other_user_id, event_id=other_event_id)
    assert (
        await http_client.get(
            f"/api/v1/payments/{payment.id}",
            headers={"Authorization": f"Bearer {other_visitor}"},
        )
    ).status_code == 403
    assert (
        await http_client.get(
            f"/api/v1/payments/{payment.id}",
            headers={"Authorization": f"Bearer {wrong_organizer}"},
        )
    ).status_code == 403

    # Owner, matching organizer, and super_admin can fetch payment.
    owner_token = issue_jwt(role="visitor", user_id=owner_id)
    matching_organizer = issue_jwt(role="organizer", user_id=uuid4(), event_id=event_id)
    admin_token = issue_jwt(role="super_admin")

    for token in (owner_token, matching_organizer, admin_token):
        res = await http_client.get(
            f"/api/v1/payments/{payment.id}",
            headers={"Authorization": f"Bearer {token}"},
        )
        assert res.status_code == 200
        assert res.json()["id"] == str(payment.id)
        assert res.json()["status"] == "pending"

    # Invalid card_last4 rejected by Pydantic v2 validation.
    invalid_res = await http_client.post(
        f"/api/v1/payments/{payment.id}/confirm",
        headers={"Authorization": f"Bearer {owner_token}"},
        json={"card_last4": "12ab"},
    )
    assert invalid_res.status_code == 422

    # Owner confirms payment with 4242 -> PAID.
    confirm_res = await http_client.post(
        f"/api/v1/payments/{payment.id}/confirm",
        headers={"Authorization": f"Bearer {owner_token}"},
        json={"card_last4": "4242"},
    )
    assert confirm_res.status_code == 200
    body = confirm_res.json()
    assert body["status"] == "paid"
    assert body["card_last4"] == "4242"
    assert body["failure_reason"] is None

    # Confirming again fails with 409 Conflict (invalid state transition).
    conflict_res = await http_client.post(
        f"/api/v1/payments/{payment.id}/confirm",
        headers={"Authorization": f"Bearer {owner_token}"},
        json={"card_last4": "4242"},
    )
    assert conflict_res.status_code == 409


async def test_rest_confirm_with_0000_marks_payment_failed(
    http_client: httpx.AsyncClient,
    session_factory: async_sessionmaker[AsyncSession],
    issue_jwt: Callable[..., str],
) -> None:
    owner_id = uuid4()
    async with session_factory() as session:
        payment = await PaymentService(session).create_payment_intent(
            CreatePaymentIntentInput(
                idempotency_key=f"rest-fail-{uuid4()}",
                event_id=uuid4(),
                order_id=uuid4(),
                user_id=owner_id,
                amount_minor=12000,
                currency="USD",
            )
        )

    owner_token = issue_jwt(role="visitor", user_id=owner_id)
    res = await http_client.post(
        f"/api/v1/payments/{payment.id}/confirm",
        headers={"Authorization": f"Bearer {owner_token}"},
        json={"card_last4": "0000"},
    )
    assert res.status_code == 200
    body = res.json()
    assert body["status"] == "failed"
    assert body["card_last4"] == "0000"
    assert body["failure_reason"] is not None
