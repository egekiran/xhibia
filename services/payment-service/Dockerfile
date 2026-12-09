# syntax=docker/dockerfile:1

# -----------------------------------------------------------------------------
# Stage 1: Install Python dependencies & compile shared proto/payment.proto
# -----------------------------------------------------------------------------
FROM python:3.12-slim AS builder

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1

WORKDIR /build

RUN python -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

COPY services/payment-service/pyproject.toml ./services/payment-service/pyproject.toml
COPY services/payment-service/app ./services/payment-service/app
COPY services/payment-service/scripts ./services/payment-service/scripts
COPY proto/payment.proto ./proto/payment.proto

RUN pip install --upgrade pip \
    && pip install ./services/payment-service \
    && python ./services/payment-service/scripts/generate_proto.py /build/proto

# -----------------------------------------------------------------------------
# Stage 2: Production runtime (FastAPI :8004 + async gRPC :50051)
# -----------------------------------------------------------------------------
FROM python:3.12-slim AS runtime

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PATH="/opt/venv/bin:$PATH"

RUN groupadd --system appgroup \
    && useradd --system --gid appgroup --create-home appuser

WORKDIR /app

COPY --from=builder /opt/venv /opt/venv
COPY --from=builder /build/services/payment-service/app ./app
COPY services/payment-service/alembic.ini ./alembic.ini
COPY services/payment-service/alembic ./alembic
COPY services/payment-service/docker/entrypoint.sh /usr/local/bin/entrypoint.sh

RUN chmod +x /usr/local/bin/entrypoint.sh \
    && chown -R appuser:appgroup /app

USER appuser

EXPOSE 8004 50051

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8004"]
