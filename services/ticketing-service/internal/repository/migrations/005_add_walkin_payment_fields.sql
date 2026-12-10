ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS payment_channel VARCHAR(20) NOT NULL DEFAULT 'online'
        CHECK (payment_channel IN ('online', 'cash', 'pos', 'free')),
    ADD COLUMN IF NOT EXISTS issued_by_user_id UUID NULL;
