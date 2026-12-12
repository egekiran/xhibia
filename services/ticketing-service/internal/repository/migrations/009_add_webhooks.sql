-- v1.1 Step 5B: HMAC-Signed Outbound Webhooks & Delivery Logs.
CREATE TABLE IF NOT EXISTS webhook_endpoints (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id UUID NOT NULL,
    url VARCHAR(500) NOT NULL,
    description VARCHAR(200) NULL,
    secret VARCHAR(128) NOT NULL,
    subscribed_events JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_webhook_endpoints_event_active
    ON webhook_endpoints (event_id, is_active);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    webhook_endpoint_id UUID NOT NULL REFERENCES webhook_endpoints(id) ON DELETE CASCADE,
    event_type VARCHAR(64) NOT NULL,
    status VARCHAR(20) NOT NULL CHECK (status IN ('succeeded', 'failed')),
    response_status INTEGER NULL,
    attempt_count INTEGER NOT NULL DEFAULT 1,
    error_message VARCHAR(500) NULL,
    delivered_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_endpoint_delivered
    ON webhook_deliveries (webhook_endpoint_id, delivered_at DESC);
