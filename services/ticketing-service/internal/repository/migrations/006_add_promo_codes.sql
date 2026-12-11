CREATE TABLE IF NOT EXISTS promo_codes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id UUID NOT NULL,
    code VARCHAR(50) NOT NULL,
    discount_type VARCHAR(20) NOT NULL CHECK (discount_type IN ('percentage', 'fixed')),
    discount_value INTEGER NOT NULL CHECK (discount_value > 0),
    max_uses INTEGER NULL CHECK (max_uses IS NULL OR max_uses >= 1),
    used_count INTEGER NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    expires_at TIMESTAMPTZ NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_promo_codes_event_code UNIQUE (event_id, code)
);

CREATE INDEX IF NOT EXISTS idx_promo_codes_event_id
    ON promo_codes (event_id);

ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS promo_code_id UUID NULL REFERENCES promo_codes(id),
    ADD COLUMN IF NOT EXISTS discount_minor INTEGER NOT NULL DEFAULT 0 CHECK (discount_minor >= 0),
    ADD COLUMN IF NOT EXISTS final_price_minor INTEGER NULL CHECK (final_price_minor IS NULL OR final_price_minor >= 0);
