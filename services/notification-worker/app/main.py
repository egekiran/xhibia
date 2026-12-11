from __future__ import annotations

import asyncio
import logging
import signal

from aiohttp import web

from app.config import Settings, get_settings
from app.consumer import (
    ExhibitorProvisionedHandler,
    RabbitMQConsumer,
    TicketCancelledHandler,
    TicketIssuedHandler,
    WaitlistSpotAvailableHandler,
)
from app.mailer import TicketMailer
from app.pdf_generator import TicketPdfGenerator

logger = logging.getLogger(__name__)


def create_health_app(consumer: RabbitMQConsumer) -> web.Application:
    app = web.Application()

    async def health_handler(_request: web.Request) -> web.Response:
        if consumer.is_healthy():
            return web.json_response(
                {
                    "status": "ok",
                    "service": "notification-worker",
                    "rabbitmq": "connected",
                },
                status=200,
            )
        return web.json_response(
            {
                "status": "error",
                "service": "notification-worker",
                "rabbitmq": "disconnected",
            },
            status=503,
        )

    app.router.add_get("/health", health_handler)
    return app


async def run_worker(settings: Settings) -> None:
    pdf_generator = TicketPdfGenerator()
    mailer = TicketMailer(settings)
    handler = TicketIssuedHandler(
        pdf_generator=pdf_generator,
        mailer=mailer,
        max_retries=settings.rabbitmq_max_delivery_retries,
        retry_delay_seconds=settings.rabbitmq_retry_delay_seconds,
    )
    exhibitor_handler = ExhibitorProvisionedHandler(
        mailer=mailer,
        max_retries=settings.rabbitmq_max_delivery_retries,
        retry_delay_seconds=settings.rabbitmq_retry_delay_seconds,
    )
    cancelled_handler = TicketCancelledHandler(
        mailer=mailer,
        max_retries=settings.rabbitmq_max_delivery_retries,
        retry_delay_seconds=settings.rabbitmq_retry_delay_seconds,
    )
    waitlist_handler = WaitlistSpotAvailableHandler(
        mailer=mailer,
        max_retries=settings.rabbitmq_max_delivery_retries,
        retry_delay_seconds=settings.rabbitmq_retry_delay_seconds,
    )
    consumer = RabbitMQConsumer(
        settings,
        handler,
        exhibitor_handler=exhibitor_handler,
        cancelled_handler=cancelled_handler,
        waitlist_handler=waitlist_handler,
    )

    health_app = create_health_app(consumer)
    runner = web.AppRunner(health_app)
    await runner.setup()
    site = web.TCPSite(runner, host=settings.health_host, port=settings.health_port)
    await site.start()
    logger.info("Health server listening on %s:%d", settings.health_host, settings.health_port)

    stop_event = asyncio.Event()
    loop = asyncio.get_running_loop()
    for sig in (signal.SIGINT, signal.SIGTERM):
        loop.add_signal_handler(sig, stop_event.set)

    try:
        await consumer.start()
        await stop_event.wait()
    finally:
        logger.info("Shutting down notification-worker...")
        await consumer.stop()
        await runner.cleanup()


def main() -> None:
    settings = get_settings()
    logging.basicConfig(
        level=getattr(logging, settings.log_level.upper(), logging.INFO),
        format="%(asctime)s %(levelname)s [%(name)s] %(message)s",
    )
    asyncio.run(run_worker(settings))


if __name__ == "__main__":
    main()
