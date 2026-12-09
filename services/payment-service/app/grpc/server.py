from __future__ import annotations

import logging

import grpc
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from app.grpc.generated import payment_pb2_grpc
from app.grpc.servicer import PaymentGrpcServicer

logger = logging.getLogger(__name__)


async def start_grpc_server(
    session_factory: async_sessionmaker[AsyncSession],
    host: str = "0.0.0.0",
    port: int = 50051,
) -> tuple[grpc.aio.Server, int]:
    server = grpc.aio.server()
    payment_pb2_grpc.add_PaymentServiceServicer_to_server(
        PaymentGrpcServicer(session_factory),
        server,
    )
    bound_port = server.add_insecure_port(f"{host}:{port}")
    if bound_port == 0:
        raise RuntimeError(f"Failed to bind gRPC server on {host}:{port}.")

    await server.start()
    logger.info("gRPC PaymentService listening on %s:%s", host, bound_port)
    return server, bound_port
