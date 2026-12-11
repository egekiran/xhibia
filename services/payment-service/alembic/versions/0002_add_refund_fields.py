"""add refund fields to payments table

Revision ID: 0002_add_refund_fields
Revises: 0001_create_payments_table
Create Date: 2026-12-11 00:00:00.000000
"""

from __future__ import annotations

from collections.abc import Sequence

import sqlalchemy as sa

from alembic import op

revision: str = "0002_add_refund_fields"
down_revision: str | None = "0001_create_payments_table"
branch_labels: str | Sequence[str] | None = None
depends_on: str | Sequence[str] | None = None


def upgrade() -> None:
    op.add_column("payments", sa.Column("refund_id", sa.String(length=100), nullable=True))
    op.add_column(
        "payments",
        sa.Column("refund_idempotency_key", sa.String(length=255), nullable=True),
    )
    op.add_column("payments", sa.Column("refund_reason", sa.String(length=255), nullable=True))
    op.add_column("payments", sa.Column("refunded_at", sa.DateTime(timezone=True), nullable=True))
    op.create_index("ix_payments_refund_id", "payments", ["refund_id"], unique=True)
    op.create_index(
        "ix_payments_refund_idempotency_key",
        "payments",
        ["refund_idempotency_key"],
        unique=True,
    )


def downgrade() -> None:
    op.drop_index("ix_payments_refund_idempotency_key", table_name="payments")
    op.drop_index("ix_payments_refund_id", table_name="payments")
    op.drop_column("payments", "refunded_at")
    op.drop_column("payments", "refund_reason")
    op.drop_column("payments", "refund_idempotency_key")
    op.drop_column("payments", "refund_id")
