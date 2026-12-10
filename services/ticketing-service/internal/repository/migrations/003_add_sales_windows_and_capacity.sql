ALTER TABLE ticket_types
    ADD COLUMN IF NOT EXISTS sales_starts_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS sales_ends_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS max_per_user INTEGER NULL CHECK (max_per_user IS NULL OR max_per_user >= 1);

CREATE TABLE IF NOT EXISTS event_capacities (
    event_id UUID PRIMARY KEY,
    max_capacity INTEGER NOT NULL CHECK (max_capacity > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
