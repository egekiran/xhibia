from __future__ import annotations

import logging
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager

from fastapi import FastAPI, Request, status
from fastapi.responses import JSONResponse
from sqlalchemy.ext.asyncio import AsyncEngine, AsyncSession, async_sessionmaker

from app.core.config import Settings, get_settings
from app.core.database import async_session_factory, engine
from app.core.exceptions import (
    InvalidPaymentInputError,
    InvalidPaymentStateError,
    PaymentForbiddenError,
    PaymentNotFoundError,
)
from app.core.security import JwtVerifier, create_jwt_verifier
from app.grpc.server import start_grpc_server
from app.routers import health, payments

logger = logging.getLogger(__name__)


def create_app(
    *,
    settings: Settings | None = None,
    db_engine: AsyncEngine | None = None,
    session_factory: async_sessionmaker[AsyncSession] | None = None,
    jwt_verifier: JwtVerifier | None = None,
    enable_grpc: bool | None = None,
) -> FastAPI:
    resolved_settings = settings or get_settings()
    resolved_engine = db_engine or engine
    resolved_session_factory = session_factory or async_session_factory
    resolved_jwt_verifier = jwt_verifier or create_jwt_verifier(resolved_settings)
    should_run_grpc = resolved_settings.grpc_enabled if enable_grpc is None else enable_grpc

    @asynccontextmanager
    async def lifespan(application: FastAPI) -> AsyncIterator[None]:
        grpc_server = None
        if should_run_grpc:
            grpc_server, bound_port = await start_grpc_server(
                resolved_session_factory,
                host=resolved_settings.grpc_host,
                port=resolved_settings.grpc_port,
            )
            application.state.grpc_port = bound_port
        try:
            yield
        finally:
            if grpc_server is not None:
                logger.info("Stopping gRPC PaymentService...")
                await grpc_server.stop(grace=5)
            if db_engine is None:
                await resolved_engine.dispose()

    application = FastAPI(
        title="Xhibia Payment Service",
        version="0.1.0",
        docs_url="/docs" if resolved_settings.app_debug else None,
        redoc_url=None,
        lifespan=lifespan,
    )

    application.state.settings = resolved_settings
    application.state.session_factory = resolved_session_factory
    application.state.jwt_verifier = resolved_jwt_verifier

    application.include_router(health.router)
    application.include_router(payments.router)

    @application.exception_handler(PaymentNotFoundError)
    async def handle_not_found(_request: Request, exc: PaymentNotFoundError) -> JSONResponse:
        return JSONResponse(
            status_code=status.HTTP_404_NOT_FOUND,
            content={"detail": str(exc)},
        )

    @application.exception_handler(PaymentForbiddenError)
    async def handle_forbidden(_request: Request, exc: PaymentForbiddenError) -> JSONResponse:
        return JSONResponse(
            status_code=status.HTTP_403_FORBIDDEN,
            content={"detail": str(exc)},
        )

    @application.exception_handler(InvalidPaymentStateError)
    async def handle_invalid_state(
        _request: Request, exc: InvalidPaymentStateError
    ) -> JSONResponse:
        return JSONResponse(
            status_code=status.HTTP_409_CONFLICT,
            content={"detail": str(exc)},
        )

    @application.exception_handler(InvalidPaymentInputError)
    async def handle_invalid_input(
        _request: Request, exc: InvalidPaymentInputError
    ) -> JSONResponse:
        return JSONResponse(
            status_code=status.HTTP_422_UNPROCESSABLE_ENTITY,
            content={"detail": str(exc)},
        )

    return application


app = create_app()
