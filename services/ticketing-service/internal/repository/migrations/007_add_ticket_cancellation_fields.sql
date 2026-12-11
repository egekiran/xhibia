-- v1.1 Step 4B: Ticket Cancellation & Refund audit metadata.
ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS cancelled_by_user_id UUID NULL,
    ADD COLUMN IF NOT EXISTS cancellation_reason VARCHAR(255) NULL,
    ADD COLUMN IF NOT EXISTS refund_id VARCHAR(100) NULL;

CREATE INDEX IF NOT EXISTS idx_tickets_cancelled_at ON tickets (cancelled_at) WHERE cancelled_at IS NOT NULL;
