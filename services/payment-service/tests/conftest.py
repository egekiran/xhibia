from __future__ import annotations

import os
import time
from collections.abc import AsyncIterator, Callable
from uuid import UUID, uuid4

import grpc
import httpx
import jwt
import pytest
import pytest_asyncio
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from sqlalchemy import text
from sqlalchemy.ext.asyncio import AsyncEngine, AsyncSession, async_sessionmaker

from app.core.config import Settings
from app.core.database import Base, create_engine_and_session_factory
from app.core.security import JwtVerifier
from app.grpc.generated import payment_pb2_grpc
from app.grpc.server import start_grpc_server
from app.main import create_app


def _generate_rsa_keypair() -> tuple[str, str]:
    private_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    private_pem = private_key.private_bytes(
        encoding=serialization.Encoding.PEM,
        format=serialization.PrivateFormat.PKCS8,
        encryption_algorithm=serialization.NoEncryption(),
    ).decode("utf-8")
    public_pem = (
        private_key.public_key()
        .public_bytes(
            encoding=serialization.Encoding.PEM,
            format=serialization.PublicFormat.SubjectPublicKeyInfo,
        )
        .decode("utf-8")
    )
    return private_pem, public_pem


@pytest.fixture(scope="session")
def rsa_keypair() -> tuple[str, str]:
    return _generate_rsa_keypair()


@pytest.fixture(scope="session")
def test_settings(rsa_keypair: tuple[str, str]) -> Settings:
    _, public_pem = rsa_keypair
    return Settings(
        app_env="testing",
        app_debug=True,
        grpc_enabled=False,
        db_host=os.getenv("TEST_DB_HOST", "127.0.0.1"),
        db_port=int(os.getenv("TEST_DB_PORT", "5432")),
        db_database=os.getenv("TEST_DB_DATABASE", "xhibia_payment_test"),
        db_username=os.getenv("TEST_DB_USERNAME", "xhibia"),
        db_password=os.getenv("TEST_DB_PASSWORD", "change_me_postgres_password"),
        jwt_issuer="xhibia-auth",
        jwt_public_key=public_pem,
    )


@pytest_asyncio.fixture(scope="session")
async def db_engine_and_factory(
    test_settings: Settings,
) -> AsyncIterator[tuple[AsyncEngine, async_sessionmaker[AsyncSession]]]:
    engine, session_factory = create_engine_and_session_factory(test_settings.database_url)
    async with engine.begin() as conn:
        await conn.run_sync(Base.metadata.drop_all)
        await conn.run_sync(Base.metadata.create_all)
    try:
        yield engine, session_factory
    finally:
        await engine.dispose()


@pytest_asyncio.fixture(autouse=True)
async def clean_payments_table(
    db_engine_and_factory: tuple[AsyncEngine, async_sessionmaker[AsyncSession]],
) -> None:
    _, session_factory = db_engine_and_factory
    async with session_factory() as session:
        async with session.begin():
            await session.execute(text("TRUNCATE TABLE payments"))


@pytest.fixture
def session_factory(
    db_engine_and_factory: tuple[AsyncEngine, async_sessionmaker[AsyncSession]],
) -> async_sessionmaker[AsyncSession]:
    _, factory = db_engine_and_factory
    return factory


@pytest.fixture
def issue_jwt(rsa_keypair: tuple[str, str]) -> Callable[..., str]:
    private_pem, _ = rsa_keypair

    def _issue(
        role: str = "visitor",
        user_id: UUID | None = None,
        event_id: UUID | None = None,
        ttl_seconds: int = 900,
        private_key_override: str | None = None,
        issuer: str = "xhibia-auth",
    ) -> str:
        now = int(time.time())
        payload = {
            "sub": str(user_id or uuid4()),
            "email": f"{role}@xhibia.test",
            "role": role,
            "event_id": str(event_id) if event_id is not None else None,
            "iss": issuer,
            "iat": now,
            "exp": now + ttl_seconds,
        }
        return jwt.encode(payload, private_key_override or private_pem, algorithm="RS256")

    return _issue


@pytest_asyncio.fixture
async def http_client(
    test_settings: Settings,
    db_engine_and_factory: tuple[AsyncEngine, async_sessionmaker[AsyncSession]],
) -> AsyncIterator[httpx.AsyncClient]:
    engine, factory = db_engine_and_factory
    app = create_app(
        settings=test_settings,
        db_engine=engine,
        session_factory=factory,
        jwt_verifier=JwtVerifier(test_settings),
        enable_grpc=False,
    )
    transport = httpx.ASGITransport(app=app)
    async with httpx.AsyncClient(transport=transport, base_url="http://testserver") as client:
        yield client


@pytest_asyncio.fixture
async def grpc_stub(
    session_factory: async_sessionmaker[AsyncSession],
) -> AsyncIterator[payment_pb2_grpc.PaymentServiceStub]:
    server, port = await start_grpc_server(session_factory, host="127.0.0.1", port=0)
    channel = grpc.aio.insecure_channel(f"127.0.0.1:{port}")
    try:
        yield payment_pb2_grpc.PaymentServiceStub(channel)
    finally:
        await channel.close()
        await server.stop(grace=1)
