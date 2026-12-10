ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS attendee_company VARCHAR(150) NULL,
    ADD COLUMN IF NOT EXISTS attendee_title VARCHAR(120) NULL;

CREATE INDEX IF NOT EXISTS idx_tickets_event_created_at ON tickets (event_id, created_at DESC);
